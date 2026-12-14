package main

import (
	"context"
	"net"
	"testing"
	"time"

	"easyspyserv/pkg/spyproto"
	"skimmaster/internal/config"
	"skimmaster/internal/spyclient"
)

func TestDaemonTone(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg, err := config.Load("../../config.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Address = ln.Addr().String()
	c, err := spyclient.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		conn, err := ln.Accept()
		if err == nil {
			spyproto.ServeTone(conn, cfg.Frequency)
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, c) }()
	for {
		s := c.Stats()
		if s.IQ.Frames > 0 && s.AF.Frames > 0 && s.FFT.Frames > 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("missing streams: %+v", s)
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("daemon did not stop")
	}
	select {
	case <-serverDone:
	case <-time.After(time.Second):
		t.Fatal("session not closed")
	}
}
