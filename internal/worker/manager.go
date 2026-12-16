// Package worker supervises independent raw sample decoders.
package worker

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"skimmaster/internal/config"
	"skimmaster/internal/router"
)

type Manager struct {
	Instance           uint64
	ReceiverGeneration uint64
	SpotSink           interface {
		Offer(Event)
		Stats() (string, string, uint64)
	}
	tap            chan Event
	tapDrops       atomic.Uint64
	Routes         router.Router
	Workers        []*Worker
	events         chan Event
	publishers     sync.Mutex
	log            *log.Logger
	initial, grace time.Duration
}

func New(cfg config.Config, logger *log.Logger) *Manager {
	m := &Manager{Routes: router.Router{}, events: make(chan Event, 256), log: logger, initial: 250 * time.Millisecond, grace: 2 * time.Second}
	for _, d := range cfg.Decoders {
		if !d.Enabled {
			continue
		}
		w := &Worker{manager: m, cfg: d, frequency: int64(cfg.Frequency), sideband: cfg.Sideband, queue: make(chan []byte, d.QueueCapacity), free: make(chan []byte, d.QueueCapacity+2), changed: make(chan struct{}), state: "stopped"}
		key := d.Stream()
		if d.Input != nil {
			key = d.Channel
			w.frequency = int64(d.Input.Frequency)
			w.sideband = d.Input.Side
		}
		for range cap(w.free) {
			w.free <- nil
		}
		m.Workers = append(m.Workers, w)
		m.Routes[key] = append(m.Routes[key], w)
	}
	return m
}

func (m *Manager) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, w := range m.Workers {
		wg.Go(func() { w.run(ctx) })
	}
	wg.Wait()
	close(m.events)
}

func (e Event) current() bool {
	w := e.owner
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.id == e.SessionID && w.src.Generation == e.Generation && live(w.src) {
		return true
	}
	w.stale.Add(1)
	return false
}

func (m *Manager) publish(e Event) {
	m.publishers.Lock()
	defer m.publishers.Unlock()
	if !e.current() {
		return
	}
	e.owner.valid.Add(1)
	if e.owner.cfg.Native && e.Message != nil {
		switch *e.Message {
		case "slot complete":
			e.owner.completed.Add(1)
		case "slot dropped: decoder busy", "slot dropped: timing gap":
			e.owner.skipped.Add(1)
		}
	}
	if e.Type == "spot" && m.SpotSink != nil {
		m.SpotSink.Offer(e)
	}
	if m.tap != nil {
		select {
		case m.tap <- e:
		default:
			select {
			case <-m.tap:
				m.tapDrops.Add(1)
			default:
			}
			m.tap <- e
		}
	}
	select {
	case m.events <- e:
		return
	default:
	}
	select {
	case old := <-m.events:
		old.owner.eventDrops.Add(1)
	default:
	}
	m.events <- e
}

// WriteEvents is the sole consumer. The producers never wait for output I/O.
func (m *Manager) WriteEvents(out io.Writer) error {
	encoder := json.NewEncoder(out)
	write := func(e Event) error { return encoder.Encode(e) }
	if console, ok := out.(interface{ WriteEvent(Event) error }); ok {
		write = console.WriteEvent
	}
	for e := range m.events {
		if e.current() {
			if err := write(e); err != nil {
				return err
			}
		}
	}
	return nil
}

type Worker struct {
	gaps, completed, skipped                       atomic.Uint64
	lastError                                      string
	manager                                        *Manager
	cfg                                            config.Decoder
	frequency                                      int64
	sideband                                       string
	mu                                             sync.Mutex // protects source changes and queue admission, never held over I/O
	src                                            router.Source
	changed                                        chan struct{}
	queue, free                                    chan []byte
	closed                                         bool
	state                                          string
	id                                             uint64
	pid                                            int
	received, written, dropped, writtenBytes       atomic.Uint64
	starts, exits, timeouts                        atomic.Uint64
	valid, malformed, oversized, stale, eventDrops atomic.Uint64
}

type Stats struct {
	Gaps, CompletedSlots, SkippedSlots             uint64
	LastStderr                                     string
	ID, State                                      string
	PID, Queued, Capacity                          int
	Generation, SessionID                          uint64
	Received, Written, Dropped, WrittenBytes       uint64
	Starts, Exits, Restarts, Timeouts              uint64
	Valid, Malformed, Oversized, Stale, EventDrops uint64
}

func (w *Worker) Stats() Stats {
	w.mu.Lock()
	defer w.mu.Unlock()
	starts := w.starts.Load()
	return Stats{Gaps: w.gaps.Load(), CompletedSlots: w.completed.Load(), SkippedSlots: w.skipped.Load(), LastStderr: w.lastError, ID: w.cfg.ID, State: w.state, PID: w.pid, Queued: len(w.queue), Capacity: cap(w.queue), Generation: w.src.Generation, SessionID: w.id,
		Received: w.received.Load(), Written: w.written.Load(), Dropped: w.dropped.Load(), WrittenBytes: w.writtenBytes.Load(),
		Starts: starts, Exits: w.exits.Load(), Restarts: max(1, starts) - 1, Timeouts: w.timeouts.Load(),
		Valid: w.valid.Load(), Malformed: w.malformed.Load(), Oversized: w.oversized.Load(), Stale: w.stale.Load(), EventDrops: w.eventDrops.Load()}
}
func live(src router.Source) bool {
	select {
	case <-src.Done:
		return false
	default:
		return src.Generation != 0
	}
}

func (w *Worker) evict() bool {
	select {
	case b := <-w.queue:
		w.free <- b
		w.dropped.Add(1)
		return true
	default:
		return false
	}
}
func (w *Worker) flush() {
	for w.evict() {
	}
}

// Discontinuity discards partial native slots on a gap before the next chunk.
func (w *Worker) Discontinuity() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		w.gap()
	}
}
func (w *Worker) gap() {
	if !w.cfg.Native || w.cfg.Mode == "CW" {
		return
	}
	w.gaps.Add(1)
	w.flush()
	// A replacement already pending cannot have consumed any of this queue.
	if w.id == 0 && w.state != "starting" {
		return
	}
	w.replace()
}
func (w *Worker) replace() {
	w.id = 0
	w.flush()
	w.queue = make(chan []byte, cap(w.queue))
	close(w.changed)
	w.changed = make(chan struct{})
}

// Offer copies into worker-owned storage. A changed source replaces the
// channel so a retiring writer cannot dequeue a new generation's samples.
func (w *Worker) Offer(src router.Source, data []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.received.Add(1)
	if w.closed || !live(src) || src.Generation < w.src.Generation {
		w.dropped.Add(1)
		return
	}
	if src.Generation > w.src.Generation {
		w.replace()
		w.src = src
	}
	var b []byte
	select {
	case b = <-w.free:
	default:
		w.gap()
		w.dropped.Add(1)
		return
	}
	if cap(b) < len(data) {
		b = make([]byte, len(data))
	}
	b = b[:len(data)]
	copy(b, data)
	select {
	case w.queue <- b:
	default:
		if w.evict() {
			w.gap()
		}
		w.queue <- b
	}
}

// EnableTelemetry installs an independent best-effort tap before Run.
// The collector uses the daemon context for cancellation.
func (m *Manager) EnableTelemetry() <-chan Event {
	m.tap = make(chan Event, 256)
	return m.tap
}
func (m *Manager) TelemetryDrops() uint64 { return m.tapDrops.Load() }

// Current rechecks ownership on dequeue after a possible restart.
func (e Event) Current() bool { return e.current() }
