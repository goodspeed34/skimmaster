package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"skimmaster/internal/config"
	"skimmaster/internal/schedule"
	"skimmaster/internal/sinks"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/webui"
	"skimmaster/internal/worker"
)

// rotate serializes acquisition epochs. Never start a new client until the
// preceding collector, child supervisors and frame consumers have returned.
func rotate(ctx context.Context, at func(time.Time) schedule.Decision, interval time.Duration, drain func(), run func(context.Context, schedule.Decision) error) error {
	for ctx.Err() == nil {
		d := at(time.Now())
		epoch, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- run(epoch, d) }()
		tick := time.NewTicker(interval)
		switching := false
		for !switching {
			select {
			case err := <-done:
				stop()
				tick.Stop()
				return err
			case <-ctx.Done():
				stop()
				tick.Stop()
				return <-done
			case <-tick.C:
				if next := at(time.Now()); next.Profile != d.Profile {
					log.Printf("schedule draining %q before %q", d.Profile, next.Profile)
					switching = true
				}
			}
		}
		tick.Stop()
		stop()
		drain()
		if err := <-done; err != nil {
			return err
		}
	}
	return nil
}

func scheduled(ctx context.Context, base config.Config, plan interface {
	At(time.Time) schedule.Decision
}, ui *webui.Server, reporters *sinks.Manager, active *atomic.Pointer[spyclient.Client], output io.Writer) error {
	var sequence atomic.Uint64
	return rotate(ctx, plan.At, time.Second, func() {
		if ui != nil {
			ui.Switching()
		}
	}, func(parent context.Context, d schedule.Decision) error {
		target, err := base.Target(d.Profile)
		if err != nil {
			return err
		}
		c, err := spyclient.NewWithSequence(target, &sequence)
		if err != nil {
			return err
		}
		active.Store(c)
		defer active.Store(nil)
		m := worker.New(target, log.Default())
		m.SpotSink = reporters
		log.Printf("schedule %s active=%q target=%s carrier=%d next=%s", d.Mode, d.Profile, target.Address, target.Frequency, d.Upcoming())
		acquire := func(child context.Context) error { return serve(child, c, m, output) }
		if ui == nil {
			return acquire(parent)
		}
		ui.Activate(target, d)
		return ui.Observe(parent, c, m, acquire)
	})
}
func inspect(cfg config.Config, plan *schedule.Plan, when string) error {
	now := time.Now().UTC()
	if when != "" {
		t, e := time.Parse(time.RFC3339, when)
		if e != nil {
			return e
		}
		now = t.UTC()
	}
	d := plan.At(now)
	target, e := cfg.Target(d.Profile)
	if e != nil {
		return e
	}
	enabled := []string{}
	for _, v := range target.Decoders {
		if v.Enabled {
			enabled = append(enabled, v.ID)
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"config": "valid", "utc": now, "schedule": d, "receiver": target.Address, "frequency": target.Frequency, "sideband": target.Sideband, "decoders": enabled})
}

func liveDiag(cfg config.Config) error {
	host, _, err := net.SplitHostPort(cfg.WebAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("--diag requires an enabled loopback listener, or use /diag through the authenticated proxy")
	}
	req, err := http.NewRequest("GET", "http://"+cfg.WebAddr+"/diag", nil)
	if err != nil {
		return err
	}
	if cfg.WebAuth {
		req.SetBasicAuth(os.Getenv("SKIMMASTER_WEB_USER"), os.Getenv("SKIMMASTER_WEB_PASSWORD"))
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("diagnostics: %s", res.Status)
	}
	var summary map[string]string
	if err = json.NewDecoder(io.LimitReader(res.Body, 1048576)).Decode(&summary); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(summary)
}
