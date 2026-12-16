package main

import (
	"bytes"
	"skimmaster/internal/worker"
	"strings"
	"testing"
	"time"
)

func TestConsole(t *testing.T) {
	var b bytes.Buffer
	c := console{&b}
	msg := "CQ K1ABC FN42"
	snr, dt := -14., .2
	e := worker.Event{Timestamp: time.Unix(1, 0), Mode: "FT8", RF: 14075500, DecoderID: "radio", Record: worker.Record{Type: "spot", SNR: &snr, DT: &dt, Message: &msg}}
	if err := c.WriteEvent(e); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"00:00:01 UTC", "14075.500 kHz", "-14.0 dB", "DT +0.20 s", msg, "radio"} {
		if !strings.Contains(b.String(), s) {
			t.Fatal(b.String())
		}
	}
	b.Reset()
	e.Type = "noise"
	c.WriteEvent(e)
	e.Type = "status"
	msg = "slot complete"
	c.WriteEvent(e)
	if b.Len() != 0 {
		t.Fatal(b.String())
	}
	msg = "fault\n\x1b[31m"
	c.WriteEvent(e)
	if strings.Count(b.String(), "\n") != 1 || strings.Contains(b.String(), "\x1b") {
		t.Fatal(b.String())
	}
}
