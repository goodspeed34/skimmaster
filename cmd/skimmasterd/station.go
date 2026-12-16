package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"skimmaster/internal/channels"
	"skimmaster/internal/config"
	"skimmaster/internal/receiver"
	"skimmaster/internal/router"
	"skimmaster/internal/schedule"
	"skimmaster/internal/sinks"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/spyproc"
	"skimmaster/internal/webui"
	"skimmaster/internal/worker"
	"sync"
	"sync/atomic"
	"time"
)

func tune(ctx context.Context, c config.Config, api *receiver.Client) (v receiver.Status, err error) {
	if api == nil {
		v.Center, v.Rate, err = spyclient.Probe(ctx, c)
		v.Max = c.Receiver.Max
		v.Generation = 1
		return
	}
	v, err = api.Request(ctx, 0, 0)
	if err == nil && v.Center != c.Frequency && v.Retunable {
		v, err = api.Request(ctx, c.Frequency, v.Generation)
	}
	return
}
func station(ctx context.Context, c config.Config, d schedule.Decision, ui *webui.Server, sinks *sinks.Manager, out io.Writer, s *spyproc.Supervisor, sequence *atomic.Uint64, active *atomic.Pointer[spyclient.Client]) error {
	r := c.Receiver
	var external spyproc.Instance
	if r.Mode == "external" && r.Control != "" {
		var err error
		external.Client, err = receiver.New(r.Control, os.Getenv("EASYSPYSERV_CONTROL_TOKEN"))
		if err != nil {
			return err
		}
	}
	if ui != nil {
		ui.Activate(c, d)
		ui.Receiver("Waiting for receiver")
	}
	for ctx.Err() == nil {
		inst := &external
		if r.Mode == "managed" {
			inst = s.Current.Load()
		}
		if inst == nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(200 * time.Millisecond):
				continue
			}
		}
		v, e := tune(ctx, c, inst.Client)
		if e != nil {
			log.Printf("receiver: %v", e)
			if ui != nil {
				ui.Receiver("Receiver unavailable")
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Second):
				continue
			}
		}
		pool, selected, e := channels.Plan(c, v.Center, v.Rate, min(v.Max, r.Max), sequence)
		if e != nil {
			return e
		}
		selected.Frequency = v.Center
		m := worker.New(selected, log.Default())
		m.SpotSink = sinks
		m.Instance = inst.ID
		m.ReceiverGeneration = v.Generation
		desc := fmt.Sprintf("%s PID %d instance %d · generation %d · %d Hz / %d S/s · %s · %d/%d channels", r.Mode, inst.PID, inst.ID, v.Generation, v.Center, v.Rate, router.Capture(v.Center, v.Rate), len(pool.List), min(r.Max, v.Max))
		if v.Center != c.Frequency {
			desc += " · requested center unavailable"
		}
		if ui != nil {
			ui.Activate(selected, d)
			ui.Receiver(desc)
		}
		log.Print(desc)
		if len(pool.List) > 0 {
			active.Store(pool.List[0].Client)
		}
		s.Demand.Store(len(pool.List) > 0)
		acquire := func(parent context.Context) error { return runPool(parent, pool, m, out, inst, v, c) }
		if ui != nil {
			e = ui.Observe(ctx, pool, m, acquire)
		} else {
			e = acquire(ctx)
		}
		s.Demand.Store(false)
		active.Store(nil)
		if e != nil {
			return e
		}
		if ui != nil {
			ui.Receiver("Waiting for receiver")
		}
	}
	return nil
}
func runPool(parent context.Context, p *channels.Pool, m *worker.Manager, out io.Writer, inst *spyproc.Instance, v receiver.Status, c config.Config) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() { m.Run(ctx) })
	wg.Go(func() { p.Run(ctx, m.Routes) })
	output := make(chan error, 1)
	// A monitor-only epoch has no workers. Its event stream ends immediately,
	// but the pool still owns the FFT subscription until a retune or shutdown.
	go func() {
		e := m.WriteEvents(out)
		output <- e
		if e != nil {
			cancel()
		}
	}()
	wg.Go(func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-inst.Done:
				cancel()
				return
			case <-tick.C:
				if inst.Client != nil {
					now, err := inst.Client.Request(ctx, 0, 0)
					if err == nil && (now.Generation != v.Generation || now.Center != v.Center || now.Rate != v.Rate) {
						cancel()
						return
					}
				} else if p.State() != spyclient.Streaming {
					center, rate, e := spyclient.Probe(ctx, c)
					if e == nil && (center != v.Center || rate != v.Rate) {
						cancel()
						return
					}
				}
			}
		}
	})
	wg.Wait()
	select {
	case e := <-output:
		return e
	case <-time.After(2 * time.Second):
		return context.DeadlineExceeded
	}
}
