package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"skimmaster/internal/schedule"
	"skimmaster/internal/worker"
	"strings"
	"testing"
	"time"
)

func TestCappedExport(t *testing.T) {
	s, _ := New(fixture())
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.state.ApplyEvent(worker.Event{Timestamp: now, DecoderID: "a", RF: 7000000, Record: worker.Record{Type: "spot", Callsign: "K1ABC"}})
	get := func(path string, code int) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		if r.Code != code {
			t.Fatal(r.Code, path)
		}
		return r
	}
	for _, path := range []string{"/spots.json", "/spots.csv", "/spots.adi"} {
		if get(path+"?since=2026-01-01T00:00:00Z&mode=cw&callsign=k1abc", 200).Header().Get("X-SkimMaster-Records") != "1" {
			t.Fatal(path)
		}
		if get(path+"?since=2026-01-01T00:00:01Z", 200).Header().Get("X-SkimMaster-Records") != "0" {
			t.Fatal(path)
		}
		for _, raw := range []string{"since=no", "limit=0", "mode=a&mode=b", "limit=201", strings.Repeat("x", 4097)} {
			get(path+"?"+raw, 400)
		}
		rows := s.state.spots.recent()
		one, _, _ := encodeSpots(path, rows, 1, MaxBytes)
		rows = append(rows, rows[0])
		for _, budget := range []int{len(one), len(one) - 1} {
			data, n, tr := encodeSpots(path, rows, 2, budget)
			if !tr || len(data) > budget || n != budget-len(one)+1 || path == "/spots.json" && !json.Valid(data) {
				t.Fatal(path, n, tr)
			}
		}
	}
	for range MaxExports {
		s.exports <- struct{}{}
	}
	get("/spots.csv", 429)
}
func TestResumeForm(t *testing.T) {
	cfg := fixture()
	cfg.WebAddr = "127.0.0.1:8080"
	s, _ := New(cfg)
	p, _ := cfg.Plan("base")
	ctl := schedule.NewController(p, 0, 0)
	s.Control(ctl)
	s.Activate(cfg, ctl.Activate(time.Now()))
	post := func(origin, token string, want int) {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8080/schedule/resume", strings.NewReader("csrf="+token))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatal(rr.Code)
		}
	}
	post("http://evil.invalid", s.token, 403)
	post("http://127.0.0.1:8080", "bad", 403)
	if ctl.At(time.Now()).Override == "" {
		t.Fatal("unauthorized")
	}
	post("http://127.0.0.1:8080", s.token, 303)
	if ctl.At(time.Now()).Override != "" {
		t.Fatal("still pinned")
	}
}
func BenchmarkEncodeSpots(b *testing.B) {
	rows := make([]Spot, MaxRecords)
	for b.Loop() {
		encodeSpots("/spots.json", rows, MaxRecords, MaxBytes)
	}
}

type blockedExport struct {
	*httptest.ResponseRecorder
	entered, release chan struct{}
}

func (b *blockedExport) Write(p []byte) (int, error) {
	close(b.entered)
	<-b.release
	return len(p), nil
}
func TestBlockedExport(t *testing.T) {
	s, _ := New(fixture())
	b := &blockedExport{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	done := make(chan struct{})
	go func() { defer close(done); s.http.Handler.ServeHTTP(b, httptest.NewRequest("GET", "/spots.json", nil)) }()
	defer func() { close(b.release); <-done }()
	select {
	case <-b.entered:
	case <-time.After(time.Second):
		t.Fatal("no response")
	}
	updated := make(chan struct{})
	go func() {
		s.state.ApplyEvent(worker.Event{DecoderID: "a", Record: worker.Record{Type: "spot", Callsign: "W1AW"}})
		close(updated)
	}()
	select {
	case <-updated:
	case <-time.After(time.Second):
		t.Fatal("export held state lock")
	}
}
func TestPendingGuardShutdown(t *testing.T) {
	s, endpoint := liveServer(t)
	s.Activate(fixture(), schedule.Decision{Profile: "base", Scheduled: "day", Guard: "minimum dwell", Eligible: time.Now().Add(time.Minute)})
	client := http.Client{Timeout: 3 * time.Second}
	resp, e := client.Get(endpoint)
	if e != nil {
		t.Fatal(e)
	}
	defer resp.Body.Close()
	if s.state.Snapshot().Status["phase"] != "waiting" {
		t.Fatal("not waiting")
	}
	start := time.Now()
	s.Shutdown()
	if time.Since(start) >= 500*time.Millisecond {
		t.Fatal("slow shutdown")
	}
}
