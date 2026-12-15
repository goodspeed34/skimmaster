// Package channels owns immutable fan-out tables for one receiver generation.
package channels

import (
	"context"
	"fmt"
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
	"skimmaster/internal/router"
	"skimmaster/internal/spyclient"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Channel struct {
	ID       string
	Input    coverage.Input
	Users    []string
	Client   *spyclient.Client
	previous uint64
}
type Pool struct {
	List []*Channel
	last time.Time
}

func Plan(cfg config.Config, center, rate uint32, capacity int, seq *atomic.Uint64) (*Pool, config.Config, error) {
	p := &Pool{}
	keys := map[coverage.Input]*Channel{}
	add := func(i coverage.Input) (*Channel, error) {
		if v := keys[i]; v != nil {
			return v, nil
		}
		if len(keys) >= capacity {
			return nil, nil
		}
		cl, e := spyclient.NewChannel(cfg, spyclient.Channel{Input: i, Center: center, RateHz: rate}, seq)
		if e != nil {
			return nil, e
		}
		v := &Channel{ID: fmt.Sprintf("%s-%d", i.Type, len(keys)+1), Input: i, Client: cl}
		keys[i] = v
		p.List = append(p.List, v)
		return v, nil
	}
	if slices.Contains(cfg.Streams, "FFT") {
		if _, e := add(coverage.Input{Type: "FFT", Frequency: center, Rate: rate}); e != nil {
			return nil, cfg, e
		}
	}
	cfg.Decoders = slices.Clone(cfg.Decoders)
	for j := range cfg.Decoders {
		d := &cfg.Decoders[j]
		if !d.Enabled {
			d.Eligibility = "disabled"
			continue
		}
		d.Eligibility = d.Input.Match(center, rate)
		if d.Eligibility != "in range" {
			d.Enabled = false
			continue
		}
		ch, e := add(*d.Input)
		if e != nil {
			return nil, cfg, e
		}
		if ch == nil {
			d.Enabled = false
			d.Eligibility = "capacity exhausted"
			continue
		}
		ch.Users = append(ch.Users, d.ID)
		d.Channel = ch.ID
	}
	return p, cfg, nil
}
func (p *Pool) Run(ctx context.Context, r router.Router) {
	var wg sync.WaitGroup
	for _, ch := range p.List {
		c := ch.Client
		wg.Go(func() { c.Run(ctx) })
		wg.Go(func() {
			frames := c.IQ()
			switch ch.Input.Type {
			case "FFT":
				frames = c.FFT()
			case "AF":
				frames = c.AF()
			}
			var gen, last uint64
			for f := range frames {
				if src := c.Connection(); src != nil && src.Generation == f.Generation && ctx.Err() == nil {
					if gen == f.Generation && f.Ordinal != last+1 {
						for _, sink := range r[ch.ID] {
							if v, ok := sink.(interface{ Discontinuity() }); ok {
								v.Discontinuity()
							}
						}
					}
					gen, last = f.Generation, f.Ordinal
					r.Dispatch(ch.ID, router.Source{Generation: f.Generation, Done: src.Done}, f.Payload)
				}
				f.Release()
			}
		})
	}
	wg.Wait()
}
func (p *Pool) State() spyclient.State {
	for _, ch := range p.List {
		if ch.Client.State() == spyclient.Streaming {
			return spyclient.Streaming
		}
	}
	if len(p.List) == 0 {
		return spyclient.Disconnected
	}
	return p.List[0].Client.State()
}
func (p *Pool) Stats() (out spyclient.Stats) {
	add := func(a *spyclient.Counters, b spyclient.Counters) {
		a.Frames += b.Frames
		a.Bytes += b.Bytes
		a.Drops += b.Drops
	}
	for _, ch := range p.List {
		s := ch.Client.Stats()
		add(&out.IQ, s.IQ)
		add(&out.AF, s.AF)
		add(&out.FFT, s.FFT)
	}
	return
}

// Rows runs on the sole telemetry collector.
func (p *Pool) Rows() (rows [][]string) {
	now := time.Now()
	for _, ch := range p.List {
		c := ch.Client
		s := c.Stats()
		n := s.IQ.Frames + s.AF.Frames + s.FFT.Frames
		drops := s.IQ.Drops + s.AF.Drops + s.FFT.Drops
		hz := 0.
		if !p.last.IsZero() {
			hz = float64(n-ch.previous) / now.Sub(p.last).Seconds()
		}
		ch.previous = n
		gen := "—"
		if src := c.Connection(); src != nil {
			gen = fmt.Sprint(src.Generation)
		}
		rows = append(rows, []string{ch.ID, ch.Input.String(), strings.Join(ch.Users, ", "), c.State().String(), fmt.Sprintf("%.1f", hz), fmt.Sprint(n), fmt.Sprint(drops), fmt.Sprint(max(1, c.Connections()) - 1), gen})
	}
	p.last = now
	return
}
func (p *Pool) Streams() string {
	var names []string
	for _, ch := range p.List {
		names = append(names, ch.Input.Type)
	}
	return strings.Join(names, " ")
}
