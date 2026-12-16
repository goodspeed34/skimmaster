package main

import (
	"bytes"
	"skimmaster/internal/worker"
	"strings"
	"testing"
)

func TestCWConsoleSpotsOnly(t *testing.T) {
	var b bytes.Buffer
	out := console{&b}
	raw := "partial copy"
	e := worker.Event{Mode: "CW", Record: worker.Record{Message: &raw}}
	for _, kind := range []string{"decode", "noise", "status", "spot"} {
		e.Type = kind
		if err := out.WriteEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	e.Callsign = "K1ABC"
	if err := out.WriteEvent(e); err != nil {
		t.Fatal(err)
	}
	if strings.Count(b.String(), "\n") != 1 || !strings.Contains(b.String(), "K1ABC") || strings.Contains(b.String(), raw) {
		t.Fatal(b.String())
	}
}
