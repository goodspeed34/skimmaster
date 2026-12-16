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
	"skimmaster/internal/spyproc"
	"skimmaster/internal/webui"
	"skimmaster/internal/worker"
)

// rotate serializes acquisition epochs. Never start a new client until the
// preceding collector, child supervisors and frame consumers have returned.
func rotate(ctx context.Context, activate, at func(time.Time) schedule.Decision, interval time.Duration, drain func(), run func(context.Context, schedule.Decision) error) error {
	return rotateWithReload(ctx, activate, at, interval, drain, run, nil)
}

func rotateWithReload(ctx context.Context, activate, at func(time.Time) schedule.Decision, interval time.Duration, drain func(), run func(context.Context, schedule.Decision) error, reload func() bool) error {
	for ctx.Err() == nil {
		d := activate(time.Now())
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
				updated := reload != nil && reload()
				if next := at(time.Now()); updated || next.Profile != d.Profile {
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
	return new(stationLifetime).run(ctx, base, plan, ui, reporters, active, output)
}

// Keep receiver and connection identities monotonic across settings reloads.
type stationLifetime struct {
	sequence   atomic.Uint64
	supervisor spyproc.Supervisor
	updates    <-chan config.Config
}

func (l *stationLifetime) run(ctx context.Context, base config.Config, plan interface {
	At(time.Time) schedule.Decision
}, ui *webui.Server, reporters *sinks.Manager, active *atomic.Pointer[spyclient.Client], output io.Writer) error {
	sequence, supervisor := &l.sequence, &l.supervisor
	supervisor.Demand.Store(false)
	if base.Receiver != nil && base.Receiver.Mode == "managed" {
		life, stop := context.WithCancel(ctx)
		joined := make(chan struct{})
		go func() { defer close(joined); supervisor.Run(life, *base.Receiver) }()
		defer func() { stop(); <-joined }()
	}
	epochBase := base
	var reload func() bool
	activate, at := plan.At, plan.At
	if p, ok := plan.(*schedule.Plan); ok {
		ctl := schedule.NewController(p, base.MinDwell.Duration, base.Cooldown.Duration)
		if ui != nil {
			ui.Control(ctl)
		}
		// Only the rotation loop changes base. Each acquisition reads a
		// separate snapshot published after the preceding epoch has joined.
		activate = func(t time.Time) schedule.Decision {
			epochBase = base
			return ctl.Activate(t)
		}
		reload = func() bool {
			select {
			case next := <-l.updates:
				replacement, err := next.Plan("")
				if err != nil {
					log.Printf("scheduler update rejected: %v", err)
					return false
				}
				base.Profiles, base.Schedule, base.SchedulePaused = next.Profiles, next.Schedule, next.SchedulePaused
				base.MinDwell, base.Cooldown = next.MinDwell, next.Cooldown
				ctl.Replace(replacement, base.MinDwell.Duration, base.Cooldown.Duration)
				log.Printf("scheduler applied: %d profiles, %d windows", len(base.Profiles), len(base.Schedule))
				return true
			default:
				return false
			}
		}
		var previous schedule.Decision
		at = func(t time.Time) schedule.Decision {
			d := ctl.At(t)
			if previous.Guard != d.Guard || d.Guard != "" && previous.Scheduled != d.Scheduled {
				log.Printf("schedule guard=%q scheduled=%s eligible=%v", d.Guard, d.Scheduled, d.Eligible)
			}
			previous = d
			if ui != nil {
				ui.Progress(d)
			}
			return d
		}
	}
	var prior string
	return rotateWithReload(ctx, activate, at, time.Second, func() {
		if ui != nil {
			ui.Switching()
		}
	}, func(parent context.Context, d schedule.Decision) error {
		target, err := epochBase.Target(d.Profile)
		if err != nil {
			return err
		}
		writer := output
		if c, ok := output.(console); ok {
			writer = &stationConsole{console: c}
		}
		if target.Receiver != nil {
			return station(parent, target, d, ui, reporters, writer, supervisor, sequence, active)
		}
		c, err := spyclient.NewWithSequence(target, sequence)
		if err != nil {
			return err
		}
		active.Store(c)
		defer active.Store(nil)
		m := worker.New(target, log.Default())
		m.SpotSink = reporters
		var ids []string
		for _, v := range target.Decoders {
			if v.Enabled && (v.Input == nil || v.Input.Match(target.Frequency, target.Receiver.Rate) == "in range") {
				ids = append(ids, v.ID)
			}
		}
		desc := fmt.Sprintf("%s %d Hz %s decoders=%v", d.Profile, target.Frequency, target.Sideband, ids)
		log.Printf("receiver %q -> %q previous generation=%d next=%d", prior, desc, sequence.Load(), sequence.Load()+1)
		prior = desc
		log.Printf("schedule %s active=%q target=%s carrier=%d next=%s", d.Mode, d.Profile, target.Address, target.Frequency, d.Upcoming())
		acquire := func(child context.Context) error { return serve(child, c, m, writer) }
		if ui == nil {
			return acquire(parent)
		}
		ui.Activate(target, d)
		return ui.Observe(parent, c, m, acquire)
	}, reload)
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
	d := schedule.NewController(plan, cfg.MinDwell.Duration, cfg.Cooldown.Duration).At(now)
	target, e := cfg.Target(d.Profile)
	if e != nil {
		return e
	}
	enabled := []string{}
	for _, v := range target.Decoders {
		if v.Enabled && (v.Input == nil || v.Input.Match(target.Frequency, target.Receiver.Rate) == "in range") {
			enabled = append(enabled, v.ID)
		}
	}
	preview := map[string]string{}
	if target.Receiver != nil {
		for _, v := range target.Decoders {
			state := v.Input.Match(target.Frequency, target.Receiver.Rate)
			if !v.Enabled {
				state = "disabled"
			}
			preview[v.ID] = state
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"estimated_coverage": preview, "config": "valid", "listener": webui.Readiness(cfg), "limits": webui.Limits(cfg), "min_dwell": cfg.MinDwell.String(), "cooldown": cfg.Cooldown.String(), "time_reference": cfg.TimeReference, "clock": "unmeasured", "cadence": "offline", "drops": "offline", "utc": now, "schedule": d, "receiver": target.Address, "frequency": target.Frequency, "sideband": target.Sideband, "decoders": enabled})
}

func liveDiag(cfg config.Config) error { return controlRequest(cfg, false) }
func controlRequest(cfg config.Config, resume bool) error {
	if cfg.WebAddr == "" {
		return fmt.Errorf("web listener disabled, restart without --profile to clear override")
	}
	host, _, err := net.SplitHostPort(cfg.WebAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("runtime control requires an enabled loopback listener, or use /diag through the authenticated proxy")
	}
	req, err := http.NewRequest("GET", "http://"+cfg.WebAddr+"/diag", nil)
	if err != nil {
		return err
	}
	if cfg.WebAuth {
		req.SetBasicAuth(os.Getenv("SKIMMASTER_WEB_USER"), os.Getenv("SKIMMASTER_WEB_PASSWORD"))
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if resume {
		req.URL.Path = "/schedule/token"
		req.Header.Set("X-SkimMaster-CLI", "1")
		token, e := client.Do(req)
		if e != nil {
			return e
		}
		body, e := io.ReadAll(io.LimitReader(token.Body, 128))
		token.Body.Close()
		if e != nil || token.StatusCode != 200 {
			return fmt.Errorf("schedule token unavailable (%s)", token.Status)
		}
		req.URL.Path = "/schedule/resume"
		req.Method = "POST"
		req.Header.Set("X-CSRF-Token", string(body))
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if resume {
		if res.StatusCode != 204 {
			return fmt.Errorf("resume: %s", res.Status)
		}
		return nil
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("diagnostics: %s", res.Status)
	}
	var summary map[string]string
	if err = json.NewDecoder(io.LimitReader(res.Body, 1048576)).Decode(&summary); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(summary)
}
