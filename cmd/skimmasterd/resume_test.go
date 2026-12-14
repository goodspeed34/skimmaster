package main

import (
	"context"
	"easyspyserv/pkg/spyproto"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"skimmaster/internal/config"
	"skimmaster/internal/schedule"
	"skimmaster/internal/sinks"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/webui"
	"skimmaster/internal/worker"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestResumeRuntime(t *testing.T) {
	cfg, e := config.Load("../../configs/schedule.example.json")
	if e != nil {
		t.Fatal(e)
	}
	exe := filepath.Join(t.TempDir(), "mock.exe")
	if data, e := exec.Command("go", "build", "-o", exe, "../../testdata/mockdecoder").CombinedOutput(); e != nil {
		t.Fatal(e, string(data))
	}
	for i := range cfg.Decoders {
		cfg.Decoders[i].Command = exe
		cfg.Decoders[i].Args = []string{"-chunk=1024"}
	}
	for _, addr := range []*string{&cfg.Address, &cfg.Profiles[0].Address} {
		ln, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		*addr = ln.Addr().String()
		t.Cleanup(func() { ln.Close() })
		go func() {
			if c, e := ln.Accept(); e == nil {
				spyproto.ServeTone(c, 7100000)
			}
		}()
	}
	cfg.Schedule = []schedule.Rule{{Profile: "day", Start: "00:00", End: "12:00"}, {Profile: "day", Start: "12:00", End: "00:00"}}
	cfg.MinDwell.Duration = 2 * time.Second
	cfg.WebAddr = "127.0.0.1:0"
	cfg.WebAuth = true
	t.Setenv("SKIMMASTER_WEB_USER", "operator")
	t.Setenv("SKIMMASTER_WEB_PASSWORD", "pass")
	ui, e := webui.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	p, e := cfg.Plan("base")
	if e != nil {
		t.Fatal(e)
	}
	sink, e := sinks.New(cfg.Sinks)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	var active atomic.Pointer[spyclient.Client]
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	go func() {
		done <- ui.Listen(ctx, func(parent context.Context) error { return scheduled(parent, cfg, p, ui, sink, &active, writer) })
		writer.Close()
	}()
	events := make(chan worker.Event, 2)
	go func() {
		dec := json.NewDecoder(reader)
		var last uint64
		for {
			var v worker.Event
			if dec.Decode(&v) != nil {
				return
			}
			if v.Type == "spot" && v.Generation > last {
				events <- v
				last = v.Generation
			}
		}
	}()
	read := func() worker.Event {
		select {
		case ev := <-events:
			return ev
		case <-ctx.Done():
			t.Fatal("timeout")
			return worker.Event{}
		}
	}
	old := read()
	prev := active.Load()
	clientCfg := cfg
	clientCfg.WebAddr = ui.Addr()
	t.Setenv("SKIMMASTER_WEB_PASSWORD", "bad")
	if controlRequest(clientCfg, true) == nil {
		t.Fatal("accepted wrong password")
	}
	t.Setenv("SKIMMASTER_WEB_PASSWORD", "pass")
	for range 2 {
		if err := controlRequest(clientCfg, true); err != nil {
			t.Fatal(err)
		}
	}
	diag := func() string {
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+ui.Addr()+"/diag", nil)
		req.SetBasicAuth("operator", "pass")
		r, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}
	if !strings.Contains(diag(), "minimum dwell") {
		t.Fatal(diag())
	}
	next := read()
	if next.Generation <= old.Generation || next.Mode != "FT8" || next.SessionID == old.SessionID || prev.OutstandingFrames() != 0 || !strings.Contains(diag(), `"transitions":"1"`) {
		t.Fatal(next, diag())
	}
	cancel()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	for _, addr := range []string{"", "192.0.2.1:8080"} {
		clientCfg.WebAddr = addr
		if controlRequest(clientCfg, true) == nil {
			t.Fatal(addr)
		}
	}
}
func TestOfflineCheck(t *testing.T) {
	if os.Getenv("SKIM_TEST_INSPECT") == "1" {
		os.Args = []string{"skimmasterd", "--check", "--config", "../../configs/schedule.example.json", "--profile", "day", "--web-addr", os.Getenv("SKIM_TEST_ADDR")}
		main()
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOfflineCheck$")
	cmd.Env = append(os.Environ(), "SKIM_TEST_INSPECT=1", "SKIM_TEST_ADDR="+ln.Addr().String(), "SKIMMASTER_WEB_PASSWORD=hidden-password")
	raw, e := cmd.CombinedOutput()
	if e != nil || !strings.Contains(string(raw), "port untested") || !strings.Contains(string(raw), `"Override":"day"`) || strings.Contains(string(raw), "hidden-password") {
		t.Fatal("offline check", e)
	}
}
