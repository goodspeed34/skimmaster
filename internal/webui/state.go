package webui

import (
	"cmp"
	"fmt"
	"skimmaster/internal/diagnostics"
	"skimmaster/internal/noise"
	"skimmaster/internal/schedule"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"skimmaster/internal/config"
	"skimmaster/internal/cwspots"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/worker"
)

type ring[T any] struct {
	data []T
	next int
}

func (r *ring[T]) push(v T) {
	if len(r.data) < cap(r.data) {
		r.data = append(r.data, v)
	} else {
		r.data[r.next] = v
	}
	r.next = (r.next + 1) % cap(r.data)
}
func (r ring[T]) recent() []T {
	x := make([]T, len(r.data))
	for i := range x {
		x[i] = r.data[(r.next+len(x)-1-i)%len(x)]
	}
	return x
}

type Row []string
type decoder struct {
	lastSpot, channel           string
	spotAt                      time.Time
	coverage, requested, tuned  string
	stats                       worker.Stats
	mode, stream, message, last string
	session                     uint64
	samples                     ring[float64]
}
type StateStore struct {
	cw                            []worker.Event
	messages                      ring[Row]
	channels                      []Row
	receiver                      string
	mu                            sync.RWMutex
	start                         time.Time
	frequency                     string
	ids                           []string
	dec                           map[string]*decoder
	spots, other                  ring[Spot]
	calls                         cwspots.Book[Spot]
	profile                       schedule.Decision
	listener, auth, limits        string
	address, sideband, transition string
	window                        time.Duration
	conn                          ConnectionSnapshot
}
type ConnectionSnapshot struct {
	Cadence      string
	Health       diagnostics.Health
	State        string
	Streams      spyclient.Stats
	Tap, Drops   uint64
	Clients      int
	File, Telnet string
	SinkDrops    uint64
}
type Snapshot struct {
	CW, CWSpots    []Row
	Messages       []Row
	Channels       []Row
	Spots          []Row `json:"-"` // exact-frequency history for export inspection
	StationLog     []Row `json:"Spots"`
	Workers, Noise []Row
	Status         map[string]string
}

func NewState(cfg config.Config) *StateStore {
	s := &StateStore{messages: ring[Row]{data: make([]Row, 0, 200)}, start: time.Now(), frequency: frequency(int64(cfg.Frequency)), dec: map[string]*decoder{}, profile: schedule.Decision{Profile: "base", Mode: "manual"}, address: cfg.Address, sideband: cfg.Sideband, window: cfg.DedupWindow.Duration, other: ring[Spot]{data: make([]Spot, 0, MaxRecords)}, spots: ring[Spot]{data: make([]Spot, 0, MaxRecords)}}
	for _, d := range cfg.Decoders {
		s.ids = append(s.ids, d.ID)
		state := "disabled"
		if d.Enabled {
			state = "stopped"
		}
		s.dec[d.ID] = &decoder{stats: worker.Stats{ID: d.ID, State: state, Capacity: d.QueueCapacity}, mode: d.Mode, stream: d.Stream()}
		// Occupied digital passbands do not measure background noise.
		switch d.Mode {
		case "FT8", "FT4", "WSPR":
		default:
			s.dec[d.ID].samples.data = make([]float64, 0, 120)
		}
		if d.Input != nil {
			x := s.dec[d.ID]
			x.channel = d.Channel
			x.coverage = d.Eligibility
			if x.coverage == "" {
				x.coverage = "waiting for receiver"
				if !d.Enabled {
					x.coverage = "disabled"
				}
			}
			x.requested = d.Name + " " + d.Input.String()
			x.stream = d.Stream() + " " + d.Channel
			x.tuned = frequency(int64(d.Input.Frequency))
			if !d.Enabled {
				x.stats.State = d.Eligibility
			}
		}
	}
	return s
}
func frequency(hz int64) string { return fmt.Sprintf("%.3f", float64(hz)/1000) }
func number(v *float64) string {
	if v == nil {
		return "—"
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}
func (d *decoder) advance(id uint64) {
	if id > d.session {
		d.session = id
		d.lastSpot = ""
		d.spotAt = time.Time{}
		d.message = ""
	}
}

// ApplyEvent returns the new spot row, if any. No event owner is retained.
func (s *StateStore) ApplyEvent(e worker.Event) Row { spot, _ := s.apply(e); return spot }
func (s *StateStore) apply(e worker.Event) (Row, Row) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.dec[e.DecoderID]
	if d == nil || e.SessionID < d.session || e.Generation < d.stats.Generation {
		return nil, nil
	}
	d.advance(e.SessionID)
	if e.Mode == "CW" && e.Type == "decode" && e.Message != nil && e.Offset != nil {
		// One latest text strip per track. Bound external decoder text, too.
		text := []rune(*e.Message)
		tail := string(text[max(0, len(text)-256):])
		e.Message = &tail
		for i, v := range s.cw {
			if v.DecoderID == e.DecoderID && v.Track == e.Track && (v.Track != 0 || v.RF == e.RF) {
				s.cw = slices.Delete(s.cw, i, i+1)
				break
			}
		}
		if len(s.cw) == 200 {
			s.cw = slices.Delete(s.cw, 0, 1)
		}
		// Never retain the event's worker owner or its buffer pool.
		s.cw = append(s.cw, worker.Event{DecoderID: e.DecoderID, SessionID: e.SessionID, RF: e.RF, Timestamp: e.Timestamp, Record: worker.Record{Message: e.Message, Offset: e.Offset, SNR: e.SNR, WPM: e.WPM, Track: e.Track}})
	}
	row := decodedRow(e)
	if row != nil {
		s.messages.push(row)
	}
	utc := e.Timestamp.UTC().Format("15:04:05")
	switch e.Type {
	case "spot":
		d.lastSpot = fmt.Sprintf("%s %s · %s kHz · %s UTC", e.Mode, e.Callsign, frequency(e.RF), utc)
		d.spotAt = e.Timestamp
		return s.addSpot(e), row
	case "status":
		if e.Message != nil {
			d.message = *e.Message
		}
	case "noise":
		if e.DB != nil && d.samples.data != nil {
			d.samples.push(*e.DB)
			d.last = utc
		}
	}
	return nil, row
}
func (s *StateStore) UpdateWorkers(stats []worker.Stats) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range stats {
		if d := s.dec[v.ID]; d != nil {
			d.advance(v.SessionID)
			if v.SessionID == 0 {
				d.message = ""
			}
			d.stats = v
		}
	}
}
func (s *StateStore) UpdateConnection(v ConnectionSnapshot) { s.mu.Lock(); s.conn = v; s.mu.Unlock() }
func str(v any) string                                      { return fmt.Sprint(v) }
func (s *StateStore) Snapshot() Snapshot {
	s.mu.RLock()
	spots := s.spots.recent()
	calls, other := s.calls.Snapshot(), s.other.recent()
	profile, freq, addr, side, stage := s.profile, s.frequency, s.address, s.sideband, s.transition
	listener, auth, limits := s.listener, s.auth, s.limits
	var dropped, events uint64
	receiver := s.receiver
	var tracks []worker.Event
	for _, v := range s.cw {
		if d := s.dec[v.DecoderID]; d != nil && v.SessionID == d.session && time.Since(v.Timestamp) < 15*time.Second {
			tracks = append(tracks, v)
		}
	}
	out := Snapshot{CW: []Row{}, CWSpots: []Row{}, Messages: s.messages.recent(), Channels: s.channels, Spots: []Row{}, Workers: []Row{}, Noise: []Row{}}
	c := s.conn
	copies := make([]decoder, 0, len(s.ids))
	for _, id := range s.ids {
		d := *s.dec[id]
		if d.samples.data != nil {
			d.samples.data = d.samples.recent()
		}
		copies = append(copies, d)
	}
	s.mu.RUnlock()
	for i, row := range out.Messages {
		if len(row) == 7 {
			out.Messages[i] = append(slices.Clone(row), "—", "—", "—")
		}
	}
	slices.SortFunc(tracks, func(a, b worker.Event) int { return cmp.Compare(a.RF, b.RF) })
	for _, v := range tracks {
		out.CW = append(out.CW, Row{frequency(v.RF), number(v.SNR), number(v.WPM), *v.Message, v.Timestamp.UTC().Format("15:04:05"), str(*v.Offset), v.DecoderID})
	}
	for _, p := range spots {
		out.Spots = append(out.Spots, p.row())
	}
	// Merge by discovery time, keeping repeated CW reports in their original position.
	out.StationLog = make([]Row, 0, min(MaxRecords, len(calls)+len(other)))
	for _, entry := range calls {
		r := entry.Latest.cwRow(entry.Hits)
		out.CWSpots = append(out.CWSpots, r)
		for len(other) > 0 && len(out.StationLog) < MaxRecords && other[0].UTC.After(entry.First) {
			out.StationLog = append(out.StationLog, other[0].row())
			other = other[1:]
		}
		if len(out.StationLog) < MaxRecords {
			out.StationLog = append(out.StationLog, r)
		}
	}
	for _, p := range other[:min(len(other), MaxRecords-len(out.StationLog))] {
		out.StationLog = append(out.StationLog, p.row())
	}
	var alerts []string
	active := 0
	for _, d := range copies {
		w := d.stats
		dropped += w.Dropped
		events += w.EventDrops
		if w.State == "running" {
			active++
		}
		out.Workers = append(out.Workers, Row{w.ID, d.mode, d.stream, w.State, str(w.PID), str(w.Generation), str(w.SessionID), fmt.Sprintf("%d/%d", w.Queued, w.Capacity), str(w.Received), str(w.Written), str(w.Dropped), str(w.Restarts), str(w.Timeouts), d.message, w.LastStderr, fmt.Sprintf("%.2f%%", diagnostics.Percent(w.Dropped, w.Received)), str(w.Valid), str(w.WrittenBytes), d.requested, d.coverage, str(w.CompletedSlots), str(w.SkippedSlots), str(w.Gaps)})
		if d.samples.data == nil {
			continue
		}
		a := d.samples.data
		result := noise.Analyze(a)
		if result.State == "spike" || result.State == "elevated" {
			alerts = append(alerts, w.ID+" "+result.State)
		}
		row := Row{w.ID, d.mode, d.stream, freq, "—", "—", "—", "—", str(len(a)), "Waiting"}
		if d.tuned != "" {
			row[3] = d.tuned
		}
		if n := len(a); n > 0 {
			row[4] = number(&a[0])
			slices.Sort(a)
			med := a[n/2]
			if n%2 == 0 {
				med = med/2 + a[n/2-1]/2
			}
			row[5], row[6], row[7], row[9] = number(&a[0]), number(&med), number(&a[n-1]), d.last
		}
		if result.State == "warming" {
			row = append(row, "—", "—", "—", result.State)
		} else {
			row = append(row, fmt.Sprintf("%.1f", result.Baseline), fmt.Sprintf("%.1f", result.MAD), fmt.Sprintf("%+.1f", result.Delta), result.State)
		}
		out.Noise = append(out.Noise, row)
	}
	st := c.Streams

	if len(alerts) == 0 {
		alerts = append(alerts, "None")
	}
	h := c.Health
	eligible := "—"
	if profile.Guard != "" {
		eligible = profile.Eligible.Format(time.RFC3339) + " (" + profile.Remaining + ")"
	}
	if stage != "draining" {
		if profile.Guard != "" {
			stage = "waiting"
		} else if c.State != "streaming" {
			stage = "connecting"
		}
	}
	out.Status = map[string]string{"receiver": receiver, "channels": str(len(out.Channels)),
		"listener": listener, "auth": auth, "limits": limits, "scheduled": profile.Scheduled, "override": profile.Override, "guard": profile.Guard, "eligible": eligible, "last": profile.Last, "transitions": str(profile.Transitions), "worker_drops": str(dropped), "event_drops": str(events), "tap": str(c.Tap),
		"connection": c.State, "uptime": time.Since(s.start).Truncate(time.Second).String(), "active": str(active),
		"iq": str(st.IQ.Frames), "af": str(st.AF.Frames), "fft": str(st.FFT.Frames),
		"drops": str(st.IQ.Drops + st.AF.Drops + st.FFT.Drops), "ui": str(c.Drops), "clients": str(c.Clients),
		"file": c.File, "telnet": c.Telnet, "sink_drops": str(c.SinkDrops),
		"alerts": strings.Join(alerts, ", "), "profile": profile.Profile, "mode": profile.Mode, "next": profile.Upcoming(), "phase": stage,
		"address": addr, "carrier": freq, "sideband": side, "clock": h.Clock,
		"cadence": fmt.Sprintf("%.1f / %.1f / %.1f", h.IQHz, h.AFHz, h.FFTHz), "bps": str(h.BytesPerSecond), "ratio": fmt.Sprintf("%.2f%%", h.DropPercent),
		"events": str(h.ValidEvents), "invalid": str(h.RejectedEvents), "utc": h.UTC.Format("15:04:05"), "config": "valid", "health": c.Cadence,
	}
	return out
}
func decodedRow(e worker.Event) Row {
	if (e.Type != "spot" && e.Type != "decode") || e.Message == nil || e.Offset == nil || strings.TrimSpace(*e.Message) == "" {
		return nil
	}
	switch e.Mode {
	case "FT4", "FT8", "WSPR":
	default:
		return nil
	}
	dt, slot := "—", "—"
	if e.DT != nil {
		dt = fmt.Sprintf("%+.2f", *e.DT)
	}
	if e.SlotMS > 0 {
		slot = time.UnixMilli(e.SlotMS).UTC().Format("15:04:05.0")
	}
	return Row{e.Timestamp.UTC().Format("01-02 15:04:05"), e.Mode, frequency(e.RF), str(*e.Offset), number(e.SNR), *e.Message, e.DecoderID, dt, number(e.Drift), slot}
}
