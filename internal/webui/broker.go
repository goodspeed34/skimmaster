package webui

import (
	"encoding/json"
	"sync"
	"sync/atomic"
)

type subscriber struct {
	ch     chan []byte
	missed atomic.Bool
}
type Broker struct {
	mu     sync.Mutex
	subs   map[*subscriber]struct{}
	closed bool
	once   sync.Once
	drops  atomic.Uint64
}

func (b *Broker) Subscribe() *subscriber {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || len(b.subs) >= 64 {
		return nil
	}
	if b.subs == nil {
		b.subs = make(map[*subscriber]struct{})
	}
	s := &subscriber{ch: make(chan []byte, 32)}
	b.subs[s] = struct{}{}
	return s
}
func (b *Broker) Count() int { b.mu.Lock(); defer b.mu.Unlock(); return len(b.subs) }
func (b *Broker) Unsubscribe(s *subscriber) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.subs[s]; ok {
		delete(b.subs, s)
		close(s.ch)
	}
}
func (b *Broker) CloseAll() {
	b.once.Do(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.closed = true
		for s := range b.subs {
			delete(b.subs, s)
			close(s.ch)
		}
	})
}
func message(kind string, v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return append(append([]byte("event: "+kind+"\ndata: "), data...), '\n', '\n')
}
func (b *Broker) Publish(msg []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs {
		select {
		case s.ch <- msg:
		default:
			s.missed.Store(true)
			b.drops.Add(1)
		}
	}
}

// Discard pending deltas before taking a replacement snapshot.
func (b *Broker) resync(s *subscriber) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !s.missed.Swap(false) {
		return false
	}
	for len(s.ch) > 0 {
		<-s.ch
	}
	return true
}
