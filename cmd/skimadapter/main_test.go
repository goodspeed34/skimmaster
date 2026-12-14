package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestAdapters(t *testing.T) {
	for _, tc := range []struct {
		mode, line string
		hz         int64
	}{
		{"CW", `{"text":"CQ DE K1ABC","frequency":-700.1,"snr":18,"wpm":24}`, -700},
		{"FT8", "125700 -13 0.1 1230 ~ CQ K1ABC FN20", 1230},
		{"WSPR", "1256 -12 0.2 0.001510 0 K1ABC FN20 30", 1510},
	} {
		var buf bytes.Buffer
		o := output{encoder: json.NewEncoder(&buf)}
		o.read(tc.mode, strings.NewReader("bad\n"+strings.Repeat("x", 100000)+"\n"+tc.line+"\n"))
		o.noise([]byte{0, 64})
		if !strings.Contains(buf.String(), "snr_db") || !strings.Contains(buf.String(), "db") || tc.mode == "CW" && !strings.Contains(buf.String(), "wpm") {
			t.Fatal(buf.String())
		}
		r := decode(tc.mode, tc.line)
		if r["offset_hz"] != tc.hz || r["callsign"] != "K1ABC" {
			t.Fatal(r)
		}
	}
	if len(wave([]byte{0, 0})) != 46 {
		t.Fatal("WAVE header")
	}
}

func TestCWRevisions(t *testing.T) {
	var buf bytes.Buffer
	o := output{encoder: json.NewEncoder(&buf)}
	o.read("CW", strings.NewReader(`{"time":1,"channel":1,"text":"CQ DE K1A ","frequency":703}
{"time":2,"channel":1,"text":"CQ DE K1AB ","frequency":703}
{"time":3,"channel":1,"text":"CQ DE K1ABC ","frequency":703}
{"time":6,"channel":1,"text":"CQ DE K1ABC K1","frequency":703}
{"time":7,"channel":1,"text":"CQ DE K1ABC K1ABC","frequency":703}
`))
	if strings.Count(buf.String(), "\n") != 1 || !strings.Contains(buf.String(), "K1ABC") {
		t.Fatal(buf.String())
	}
}
