package webui

import (
	"skimmaster/internal/config"
	"skimmaster/internal/worker"
	"testing"
)

func TestDigitalPassbandsExcluded(t *testing.T) {
	c := config.Default()
	for _, mode := range []string{"CW", "FT8", "FT4", "WSPR"} {
		c.Decoders = append(c.Decoders, config.Decoder{ID: mode, Mode: mode, Enabled: true})
	}
	s := NewState(c)
	for _, d := range c.Decoders {
		db := -90.
		s.ApplyEvent(worker.Event{DecoderID: d.ID, Mode: d.Mode, Record: worker.Record{Type: "noise", DB: &db}})
		if d.Mode != "CW" && s.dec[d.ID].samples.data != nil {
			t.Fatal(d.Mode)
		}
	}
	snap := s.Snapshot()
	if len(snap.Noise) != 1 || snap.Noise[0][0] != "CW" || len(snap.Workers) != 4 {
		t.Fatal(snap.Noise)
	}
}
