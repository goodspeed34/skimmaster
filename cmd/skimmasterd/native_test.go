//go:build realdecoders

package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"skimmaster/internal/bundle"
	"skimmaster/internal/config"
	"skimmaster/internal/sinks"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/webui"
)

// This live smoke test intentionally makes no assertion about FT slot phase.
// The worker recording test handles source UTC separately.
func TestNativeStation(t *testing.T) {
	wav := os.Getenv("SKIM_TEST_RECORDING")
	if wav == "" {
		t.Skip("15 m RF64 recording unavailable")
	}
	root, e := filepath.Abs(filepath.Join("../../dist", runtime.GOOS+"-"+runtime.GOARCH))
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := config.Load("../../configs/15m-native.example.json")
	if e != nil {
		t.Fatal(e)
	}
	r := cfg.Receiver
	r.Command = filepath.Join(root, bundle.Binary("easyspyserv"))
	r.File = wav
	r.Address = freePort(t)
	r.Control = freePort(t)
	cfg.Address = r.Address
	cfg.WebAddr = freePort(t)
	t.Setenv("PATH", filepath.Join(root, "decoders")+string(os.PathListSeparator)+os.Getenv("PATH"))
	if e = bundle.Configure(&cfg); e != nil {
		t.Fatal(e)
	}
	plan, e := cfg.Plan("base")
	if e != nil {
		t.Fatal(e)
	}
	ui, e := webui.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	sink, e := sinks.New(cfg.Sinks)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 110*time.Second)
	done := make(chan error, 1)
	go func() {
		done <- ui.Listen(ctx, func(parent context.Context) error {
			return scheduled(parent, cfg, plan, ui, sink, new(atomic.Pointer[spyclient.Client]), io.Discard)
		})
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("shutdown timed out")
		}
	}()
	get := func(path string) string {
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+cfg.WebAddr+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	for ctx.Err() == nil {
		if strings.Contains(get("/spots.json"), "OK2PVF") && strings.Contains(get("/channels"), "OK2PVF") {
			for p, want := range map[string]string{"/overview": "OK2PVF", "/spots.adi": "OK2PVF", "/spots.csv": "OK2PVF", "/noise": "15m-ft8", "/channels": "15m-cw", "/workers": "15m-ft4"} {
				if !strings.Contains(get(p), want) {
					t.Errorf("%s missing %s", p, want)
				}
			}
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("no real CW spot before end of test")
}
