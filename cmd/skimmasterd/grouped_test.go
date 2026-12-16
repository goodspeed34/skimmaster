package main

import (
	"bytes"
	"skimmaster/internal/worker"
	"strings"
	"testing"
)

func TestCWTerminalFrequencyState(t *testing.T) {
	var b bytes.Buffer
	c := stationConsole{console: console{&b}}
	for _, r := range []struct {
		hz   int64
		call string
	}{{7030070, "K1ABC"}, {7030101, "k1abc"}, {7030150, "K1ABC"}, {7030050, "W1AW"}} {
		if err := c.WriteEvent(worker.Event{RF: r.hz, Mode: "CW", Record: worker.Record{Type: "spot", Callsign: r.call}}); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Count(b.String(), "\n") != 3 || strings.Count(b.String(), "7030.1 kHz") != 2 || strings.Contains(b.String(), "k1abc") {
		t.Fatal(b.String())
	}
}
