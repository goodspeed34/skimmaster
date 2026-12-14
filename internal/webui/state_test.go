package webui

import (
	"skimmaster/internal/config"
	"skimmaster/internal/worker"
	"sync"
	"testing"
	"time"
)

func fixture() config.Config {
	c := config.Default()
	c.Decoders = []config.Decoder{{ID: "a", Mode: "CW", Enabled: true, Command: "cw", Args: []string{"--secret=NEVER_RENDER"}}, {ID: "b", Mode: "SSTV"}}
	return c
}
func TestState(t *testing.T) {
	s := NewState(fixture())
	for i := range 220 {
		s.ApplyEvent(worker.Event{DecoderID: "a", Record: worker.Record{Type: "spot", Callsign: str(i)}})
		db := float64(i)
		s.ApplyEvent(worker.Event{DecoderID: "a", Record: worker.Record{Type: "noise", DB: &db}})
	}
	for _, db := range []float64{-10, -80, -12} {
		s.ApplyEvent(worker.Event{DecoderID: "b", Record: worker.Record{Type: "noise", DB: &db}})
	}
	x := s.Snapshot()
	if len(x.Spots) != 200 || x.Spots[0][3] != "219" || x.Spots[199][3] != "20" || x.Noise[0][6] != "159.5" || x.Noise[0][5] != "100" || x.Noise[1][6] != "-12" || x.Workers[1][3] != "disabled" {
		t.Fatal(x.Noise)
	}
	s.UpdateWorkers([]worker.Stats{{ID: "a", Generation: 4, SessionID: 5}})
	if s.ApplyEvent(worker.Event{DecoderID: "a", Generation: 3, SessionID: 4, Record: worker.Record{Type: "spot"}}) != nil {
		t.Fatal("accepted stale event")
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for range 100 {
				s.ApplyEvent(worker.Event{DecoderID: "a", Generation: 4, SessionID: 5, Record: worker.Record{Type: "spot"}})
				s.Snapshot()
			}
		})
	}
	wg.Wait()
}
func TestBroker(t *testing.T) {
	var b Broker
	slow := b.Subscribe()
	fast := b.Subscribe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			b.Publish(nil)
			<-fast.ch
		}
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("blocked publish")
	}
	if b.drops.Load() != 968 || !b.resync(slow) || len(slow.ch) != 0 {
		t.Fatal(b.drops.Load())
	}
	for range 62 {
		b.Subscribe()
	}
	if b.Subscribe() != nil {
		t.Fatal("subscriber limit")
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { b.Publish(nil); b.Unsubscribe(slow); b.CloseAll() })
	}
	wg.Wait()
	for range fast.ch {
	}
	if b.Count() != 0 || b.Subscribe() != nil {
		t.Fatal("closed broker")
	}
}
func BenchmarkPublish(b *testing.B) {
	var broker Broker
	broker.Subscribe()
	msg := []byte("test")
	for b.Loop() {
		broker.Publish(msg)
	}
}
