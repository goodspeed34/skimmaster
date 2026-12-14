package main

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"easyspyserv/pkg/spyproto"
	"skimmaster/internal/config"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/webui"
	"skimmaster/internal/worker"
)

func TestConsolePipeline(t *testing.T) {
	name := "mockdecoder"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe := filepath.Join(t.TempDir(), name)
	if out, e := exec.Command("go", "build", "-o", exe, "../../testdata/mockdecoder").CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, out)
	}
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	go func() {
		if conn, err := ln.Accept(); err == nil {
			spyproto.ServeTone(conn, 7100000)
		}
	}()
	cfg, e := config.Load("../../config.mock.json")
	if e != nil {
		t.Fatal(e)
	}
	cfg.Address = ln.Addr().String()
	cfg.WebAddr = "127.0.0.1:0"
	for i := range cfg.Decoders {
		d := &cfg.Decoders[i]
		d.Command = exe
		d.Args = []string{"-chunk=1024"}
		if d.Mode == "SSTV" {
			d.Args = append(d.Args, "-exit-after=4")
		}
	}
	c, e := spyclient.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	m := worker.New(cfg, log.New(io.Discard, "", 0))
	ui, e := webui.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	ready := make(chan string, 1)
	go func() {
		done <- ui.Run(ctx, c, m, func(parent context.Context) error {
			ready <- "http://" + ui.Addr()
			return serve(parent, c, m, io.Discard)
		})
	}()
	var base string
	select {
	case base = <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	get := func(path string) *http.Response {
		req, err := http.NewRequestWithContext(ctx, "GET", base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 {
			t.Fatal(res.Status)
		}
		return res
	}
	stream := get("/events")
	defer stream.Body.Close()
	page := func(path string) string {
		res := get(path)
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if !strings.Contains(page("/config"), ui.Addr()) {
		t.Fatal("incorrect listener")
	}
	restart := regexp.MustCompile(`<tr><td>sstv-1</td>(?:<td>[^<]*</td>){10}<td>[1-9][0-9]*</td>`)
	for {
		if strings.Contains(page("/overview"), "K1ABC") && strings.Contains(page("/noise"), "-95") && m.Workers[2].Stats().Restarts > 0 {
			workers := page("/workers")
			if restart.MatchString(workers) && strings.Contains(workers, "decoder debug") && strings.Contains(workers, "<th>Restarts</th>") {
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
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
