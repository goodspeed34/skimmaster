package worker

import (
	"skimmaster/internal/config"
	"skimmaster/internal/router"
	"testing"
)

func TestSlotGap(t *testing.T) {
	w := New(config.Config{Decoders: []config.Decoder{{Native: true, Enabled: true, Mode: "FT8", QueueCapacity: 2}}}, nil).Workers[0]
	src := router.Source{Generation: 1}
	w.Offer(src, []byte{1})
	w.Offer(src, []byte{2})
	w.id = 2
	old := w.changed
	w.Offer(src, []byte{3})
	select {
	case <-old:
	default:
		t.Fatal("old session survived")
	}
	s := w.Stats()
	if s.Gaps != 1 || s.Dropped != 2 || s.SessionID != 0 || len(w.queue) != 1 {
		t.Fatal(s)
	}
	w.Discontinuity()
	if len(w.free) != cap(w.free) {
		t.Fatal("leaked chunk")
	}
}
