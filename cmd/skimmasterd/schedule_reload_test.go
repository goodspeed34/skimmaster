package main

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"skimmaster/internal/config"
	"skimmaster/internal/schedule"
	"skimmaster/internal/sinks"
	"skimmaster/internal/spyclient"
)

func TestReplaceScheduleKeepsReceiver(t *testing.T) {
	c := config.Default()
	r := config.DefaultReceiver()
	r.Address, r.Control, r.Command = freePort(t), freePort(t), buildReceiver(t)
	c.Address, c.Frequency, c.Receiver = r.Address, r.Frequency, &r
	plan, e := c.Plan("")
	if e != nil {
		t.Fatal(e)
	}
	reports, e := sinks.New(c.Sinks)
	if e != nil {
		t.Fatal(e)
	}
	changes := make(chan config.Config, 1)
	life := stationLifetime{updates: changes}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	done := make(chan error, 1)
	var active atomic.Pointer[spyclient.Client]
	go func() {
		done <- life.run(ctx, c, plan, nil, reports, &active, io.Discard)
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("shutdown timeout")
		}
	}()
	var pid int
	wait := func(center uint32) {
		t.Helper()
		for ctx.Err() == nil {
			if inst := life.supervisor.Current.Load(); inst != nil {
				status, err := inst.Client.Request(ctx, 0, 0)
				client := active.Load()
				if err == nil && status.Center == center && client != nil && client.State() == spyclient.Streaming {
					if pid != 0 && pid != inst.PID {
						t.Fatal("managed process replaced")
					}
					pid = inst.PID
					return
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("never tuned to %d", center)
	}
	wait(r.Frequency)
	next := c
	hz := uint32(7100000)
	next.Profiles = []config.Profile{{Name: "night", Frequency: &hz}}
	next.Schedule = []schedule.Rule{{Profile: "night", Start: "00:00", End: "12:00"}, {Profile: "night", Start: "12:00", End: "00:00"}}
	changes <- next
	wait(hz)
	next.SchedulePaused = true
	changes <- next
	wait(r.Frequency)
}
