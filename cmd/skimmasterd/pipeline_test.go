package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"easyspyserv/pkg/spyproto"
	"skimmaster/internal/config"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/worker"
)

func TestPipeline(t *testing.T) {
	name := "mockdecoder"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe := filepath.Join(t.TempDir(), name)
	if out, e := exec.Command("go", "build", "-o", exe, "../../testdata/mockdecoder").CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, out)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	peers := make(chan net.Conn, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	go func() {
		for range 2 {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			peers <- conn
			spyproto.ServeTone(conn, 7100000)
		}
	}()
	cfg, err := config.Load("../../config.mock.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Address = ln.Addr().String()
	cfg.Sideband = "LSB"
	cfg.Frequency = 7101000
	cfg.InitialDelay.Duration = 10 * time.Millisecond
	for i := range cfg.Decoders {
		d := &cfg.Decoders[i]
		d.Command = exe
		d.Args = []string{"-chunk=1024"}
		d.QueueCapacity = 2
		if d.Mode == "SSTV" {
			d.Args = append(d.Args, "-stall-after=1")
			d.WriteTimeout.Duration = 250 * time.Millisecond
		}
	}
	c, err := spyclient.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m := worker.New(cfg, log.New(io.Discard, "", 0))
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	go func() { done <- serve(ctx, c, m, writer); writer.Close() }()
	events := make(chan worker.Event, 64)
	go func() {
		defer close(events)
		dec := json.NewDecoder(reader)
		for {
			var e worker.Event
			if dec.Decode(&e) != nil {
				return
			}
			select {
			case events <- e:
			case <-ctx.Done():
				// Drain any in-flight record while the daemon joins its workers.
				io.Copy(io.Discard, reader)
				return
			}
		}
	}()
	ids := map[string]uint64{}
	for gen := uint64(1); gen <= 2; gen++ {
		seen := map[string]bool{}
		for len(seen) < 3 || gen == 1 && m.Workers[2].Stats().Restarts == 0 {
			select {
			case <-ctx.Done():
				t.Fatalf("timeout gen=%d seen=%v stats=%+v", gen, seen, m.Workers[2].Stats())
			case e, ok := <-events:
				if !ok {
					t.Fatal("invalid or closed stdout")
				}
				if e.Generation < gen || e.Type != "spot" {
					continue
				}
				expected := int64(7100300)
				if e.Mode == "CW" {
					expected = 7101700
				}
				if e.RF != expected || e.Generation != gen || e.Timestamp.IsZero() {
					t.Fatal(e)
				}
				if !seen[e.Mode] && e.SessionID <= ids[e.Mode] {
					t.Fatal("stale session", e)
				}
				ids[e.Mode] = e.SessionID
				seen[e.Mode] = true
			}
		}
		if !seen["CW"] || !seen["FT8"] || !seen["SSTV"] {
			t.Fatal(seen)
		}
		if gen == 1 {
			if st := m.Workers[2].Stats(); st.Timeouts == 0 || st.Dropped == 0 {
				t.Fatal(st)
			}
			(<-peers).Close()
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown timeout")
	}
	if n := c.OutstandingFrames(); n != 0 {
		t.Fatalf("%d unreleased source frames", n)
	}
	for _, w := range m.Workers {
		if st := w.Stats(); st.Starts != st.Exits || st.PID != 0 || st.Queued != 0 {
			t.Fatal(st)
		}
	}
}
