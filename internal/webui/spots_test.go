package webui

import (
	"encoding/json"
	"net/http/httptest"
	"skimmaster/internal/schedule"
	"skimmaster/internal/worker"
	"strings"
	"testing"
	"time"
)

func TestExports(t *testing.T) {
	cfg := fixture()
	cfg.DedupWindow.Duration = time.Minute
	s, e := New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	base := time.Now()
	add := func(call string, hz int64, sec int) {
		s.state.ApplyEvent(worker.Event{DecoderID: "a", Timestamp: base.Add(time.Duration(sec) * time.Second), RF: hz, Record: worker.Record{Type: "spot", Callsign: call}})
	}
	add("K1ABC", 7000000, 0)
	add("W1AW", 7000000, 1)
	add("k1abc", 7000000, 2)
	if got := s.state.Snapshot().Spots; len(got) != 2 || got[0][8] != "2" || got[1][3] != "W1AW" {
		t.Fatal(got)
	}
	add("K1ABC", 7000001, 3)
	add("K1ABC", 7000000, 64)
	get := func(path string) string {
		rr := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
		if rr.Code != 200 {
			t.Fatal(path, rr.Code)
		}
		return rr.Body.String()
	}
	var rows []Spot
	if json.Unmarshal([]byte(get("/spots.json?callsign=K1ABC&mode=cw&limit=2")), &rows) != nil || len(rows) != 2 || rows[0].RF != 7000000 || rows[1].RF != 7000001 {
		t.Fatal(rows)
	}
	if !strings.Contains(get("/spots.adi"), "<CALL:5>K1ABC") || !strings.Contains(get("/spots.csv"), "rf_hz") {
		t.Fatal("exports")
	}
	for i := range 5000 {
		add("K1ABC", int64(7000000+i), i)
	}
	add("K1ABC", 7004990, 5001)
	if rows := s.state.Snapshot().Spots; len(rows) != 200 || rows[0][8] != "2" || rows[1][1] != "7004.999" {
		t.Fatal(rows[:2])
	}
	for i := range 14 {
		v := -100.
		if i == 13 {
			v = -80
		}
		s.state.ApplyEvent(worker.Event{DecoderID: "a", Record: worker.Record{Type: "noise", DB: &v}})
	}
	if !strings.Contains(get("/overview"), "a spike") || !strings.Contains(get("/noise"), "spike") {
		t.Fatal("alert")
	}
	s.Activate(cfg, schedule.Decision{Profile: "day", Mode: "automatic"})
	add("K1ABC", 7004990, 5002)
	if rows := s.state.Snapshot().Spots; rows[0][8] != "1" || !strings.Contains(get("/diag"), "day") || strings.Contains(get("/noise"), "spike") {
		t.Fatal("profile mismatch")
	}
}
