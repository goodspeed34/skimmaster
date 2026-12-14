// Package sinks isolates slow spot reporters from decoder publication.
package sinks

import (
	"context"
	"net"
	"skimmaster/internal/config"
	"skimmaster/internal/worker"
	"sync"
	"sync/atomic"
)

type queue struct {
	ch     chan worker.Event
	drops  atomic.Uint64
	failed atomic.Bool
}

func (q *queue) offer(e worker.Event) {
	select {
	case q.ch <- e:
		return
	default:
	}
	select {
	case <-q.ch:
		q.drops.Add(1)
	default:
	}
	q.ch <- e
}

type Manager struct {
	file, telnet queue
	listener     net.Listener
	cfg          config.Sinks
	clients      sync.WaitGroup
}

func New(cfg config.Sinks) (*Manager, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	m := &Manager{cfg: cfg}
	if cfg.File != "" {
		m.file.ch = make(chan worker.Event, 256)
	}
	if cfg.Telnet != "" {
		ln, err := net.Listen("tcp", cfg.Telnet)
		if err != nil {
			return nil, err
		}
		m.listener = ln
		m.telnet.ch = make(chan worker.Event, 256)
	}
	return m, nil
}

// Offer is called by the single serialized publisher. No I/O or client locks.
func (m *Manager) Offer(e worker.Event) {
	if e.Type != "spot" {
		return
	}
	if m.file.ch != nil {
		m.file.offer(e)
	}
	if m.telnet.ch != nil {
		m.telnet.offer(e)
	}
}
func (q *queue) health() string {
	if q.ch == nil {
		return "off"
	}
	if q.failed.Load() {
		return "error"
	}
	return "ready"
}
func (m *Manager) Stats() (string, string, uint64) {
	return m.file.health(), m.telnet.health(), m.file.drops.Load() + m.telnet.drops.Load()
}
func (m *Manager) Run(ctx context.Context) {
	var wg sync.WaitGroup
	if m.file.ch != nil {
		wg.Go(func() { m.logFile(ctx) })
	}
	if m.listener != nil {
		wg.Go(func() { m.cluster(ctx) })
	}
	wg.Wait()
}
