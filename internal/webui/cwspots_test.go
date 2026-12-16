package webui

import (
	"net/http/httptest"
	"skimmaster/internal/config"
	"skimmaster/internal/schedule"
	"skimmaster/internal/worker"
	"strings"
	"testing"
	"time"
)

func TestCWFrequencyState(t *testing.T) {
	cfg := fixture()
	cfg.Decoders = append(cfg.Decoders, config.Decoder{ID: "digital", Mode: "FT8", Enabled: true})
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	add := func(hz int64, call string, sec int64) Row {
		return s.state.ApplyEvent(worker.Event{Mode: "CW", DecoderID: "a", RF: hz, Timestamp: time.Unix(sec, 0), Record: worker.Record{Type: "spot", Callsign: call}})
	}
	add(14025070, "K1ABC", 1)
	add(14025150, "W1AW", 2)
	s.state.ApplyEvent(worker.Event{DecoderID: "digital", Mode: "FT8", RF: 14075070, Timestamp: time.Unix(3, 0), Record: worker.Record{Type: "spot", Callsign: "JA1ABC"}})
	if add(14025149, "K1ABC", 4) != nil {
		t.Fatal("duplicate prepended")
	}
	x := s.state.Snapshot()
	if len(x.CWSpots) != 2 || x.CWSpots[0][1] != "14025.2" || x.CWSpots[1][1] != "14025.1" || x.CWSpots[1][8] != "2" || x.CWSpots[1][0] != "00:00:04" {
		t.Fatal(x.CWSpots)
	}
	if len(x.StationLog) != 3 || x.StationLog[0][1] != "14075.070" || x.StationLog[2][8] != "2" {
		t.Fatal(x.StationLog)
	}
	for _, path := range []string{"/cw", "/overview"} {
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if strings.Count(w.Body.String(), ">K1ABC<") != 1 || !strings.Contains(w.Body.String(), ">14025.1<") {
			t.Error(path)
		}
	}
	if add(14025050, "VK2ABC", 5) == nil {
		t.Fatal("missing replacement")
	}
	x = s.state.Snapshot()
	if len(x.CWSpots) != 2 || x.CWSpots[0][3] != "VK2ABC" || x.CWSpots[0][8] != "1" {
		t.Fatal(x.CWSpots)
	}
	s.Activate(cfg, schedule.Decision{Profile: "day"})
	if len(s.state.Snapshot().CWSpots) != 0 {
		t.Fatal("old profile retained")
	}
}
