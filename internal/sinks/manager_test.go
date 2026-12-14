package sinks

import (
	"bufio"
	"context"
	"net"
	"os"
	"path/filepath"
	"skimmaster/internal/config"
	"skimmaster/internal/worker"
	"strings"
	"testing"
	"time"
)

func spot() worker.Event {
	snr, wpm := 18., 24.
	return worker.Event{Mode: "CW", RF: 7030000, Timestamp: time.Date(2026, 12, 14, 12, 57, 0, 0, time.UTC), Record: worker.Record{Type: "spot", Callsign: "K1ABC", SNR: &snr, WPM: &wpm}}
}
func TestRotation(t *testing.T) {
	for _, format := range []string{"adif", "ndjson"} {
		r := rotation{base: filepath.Join(t.TempDir(), "log"), limit: 1, format: format}
		e := spot()
		for range 2 {
			if err := r.append(e); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Millisecond)
		}
		e.Timestamp = e.Timestamp.AddDate(0, 0, 1)
		if err := r.append(e); err != nil {
			t.Fatal(err)
		}
		r.close()
		paths, _ := filepath.Glob(r.base + "*")
		if len(paths) != 3 {
			t.Fatal(paths)
		}
		for _, p := range paths {
			b, err := os.ReadFile(p)
			if err != nil || !strings.Contains(string(b), "K1ABC") || format == "adif" && !strings.Contains(string(b), "<FREQ:8>7.030000") {
				t.Fatal(err, string(b))
			}
		}
	}
}
func TestBounded(t *testing.T) {
	m := Manager{file: queue{ch: make(chan worker.Event, 256)}, telnet: queue{ch: make(chan worker.Event, 256)}}
	e := spot()
	for i := range 10000 {
		e.RF = int64(i)
		m.Offer(e)
	}
	_, _, drops := m.Stats()
	if drops != 2*9744 || (<-m.file.ch).RF != 9744 || (<-m.telnet.ch).RF != 9744 {
		t.Fatal(drops)
	}
}
func TestFeed(t *testing.T) {
	cfg := config.Default().Sinks
	cfg.Telnet = "127.0.0.1:0"
	cfg.Station = "BI1XJT"
	m, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	c, err := net.Dial("tcp", m.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		for ctx.Err() == nil {
			m.Offer(spot())
			time.Sleep(5 * time.Millisecond)
		}
	}()
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || line != "DX de BI1XJT-#: 7030.0 K1ABC CW 18 dB 24 WPM 1257Z\r\n" {
		t.Fatal(line, err)
	}
	stop()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("slow shutdown")
	}
	<-sent
}
func BenchmarkSaturated(b *testing.B) {
	m := Manager{file: queue{ch: make(chan worker.Event, 256)}, telnet: queue{ch: make(chan worker.Event, 256)}}
	e := spot()
	for b.Loop() {
		m.Offer(e)
	}
}
