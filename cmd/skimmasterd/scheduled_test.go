package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"easyspyserv/pkg/spyproto"
	"skimmaster/internal/config"
	"skimmaster/internal/schedule"
	"skimmaster/internal/sinks"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/webui"
	"skimmaster/internal/worker"
)

type testPlan struct{ switched atomic.Bool }

func (p *testPlan) At(time.Time) schedule.Decision {
	name := "base"
	if p.switched.Load() {
		name = "day"
	}
	return schedule.Decision{Profile: name, Mode: "automatic"}
}
func TestRotation(t *testing.T) {
	cfg, err := config.Load("../../configs/schedule.example.json")
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "mockdecoder")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if b, err := exec.Command("go", "build", "-o", exe, "../../testdata/mockdecoder").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	for i := range cfg.Decoders {
		cfg.Decoders[i].Command = exe
		cfg.Decoders[i].Args = []string{"-chunk=1024"}
	}
	receiver := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			if conn, e := ln.Accept(); e == nil {
				spyproto.ServeTone(conn, 7100000)
			}
		}()
		return ln.Addr().String()
	}
	cfg.Address = receiver()
	cfg.Profiles[0].Address = receiver()
	cfg.WebAddr = "127.0.0.1:0"
	ui, err := webui.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sink, err := sinks.New(cfg.Sinks)
	if err != nil {
		t.Fatal(err)
	}
	plan := new(testPlan)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var active atomic.Pointer[spyclient.Client]
	ready := make(chan string, 1)
	done := make(chan error, 1)
	reader, writer := io.Pipe()
	defer reader.Close()
	go func() {
		done <- ui.Listen(ctx, func(parent context.Context) error {
			ready <- "http://" + ui.Addr()
			return scheduled(parent, cfg, plan, ui, sink, &active, writer)
		})
		writer.Close()
	}()
	var base string
	select {
	case base = <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	client := &http.Client{Timeout: 12 * time.Second}
	sse, e := client.Get(base + "/events")
	if e != nil {
		t.Fatal(e)
	}
	defer sse.Body.Close()
	first := make(chan worker.Event, 2)
	go func() {
		dec := json.NewDecoder(reader)
		var last uint64
		for {
			var e worker.Event
			if dec.Decode(&e) != nil {
				return
			}
			if e.Type == "spot" && e.Generation > last {
				last = e.Generation
				first <- e
			}
		}
	}()
	read := func() worker.Event {
		select {
		case e := <-first:
			return e
		case <-ctx.Done():
			t.Fatal("rotation timeout")
			return worker.Event{}
		}
	}
	old := read()
	prev := active.Load()
	if old.Mode != "CW" || old.RF != 7100700 {
		t.Fatal(old)
	}
	plan.switched.Store(true)
	next := read()
	if next.Mode != "FT8" || next.RF != 14074700 || next.Generation <= old.Generation || next.SessionID == old.SessionID || prev.State() != spyclient.Stopped || prev.OutstandingFrames() != 0 {
		t.Fatal(next, prev.State(), prev.OutstandingFrames())
	}
	for _, path := range []string{"/config", "/diag"} {
		res, e := client.Get(base + path)
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(res.Body)
		res.Body.Close()
		if e != nil || !strings.Contains(string(data), "day") || !strings.Contains(string(data), cfg.Profiles[0].Address) {
			t.Fatal(path, e, string(data))
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("shutdown timeout")
	}
}
