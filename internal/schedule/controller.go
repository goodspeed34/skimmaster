package schedule

import (
	"fmt"
	"sync"
	"time"
)

// Controller owns one acquisition lifetime at a time. Only Activate commits
// a change, after all consumers of the previous receiver have joined.
type Controller struct {
	mu                     sync.Mutex
	plan                   Plan
	override, active, last string
	since                  time.Time
	departed               map[string]time.Time
	dwell, cool            time.Duration
	count                  uint64
}

func NewController(p *Plan, dwell, cool time.Duration) *Controller {
	c := &Controller{plan: *p, override: p.manual, dwell: dwell, cool: cool, departed: make(map[string]time.Time)}
	c.plan.manual = ""
	for _, v := range p.slots {
		if v != "base" {
			c.plan.automatic = true
			break
		}
	}
	return c
}
func (c *Controller) Resume() { c.mu.Lock(); c.override = ""; c.mu.Unlock() }
func (c *Controller) decision(t time.Time) Decision {
	d := c.plan.At(t)
	d.Scheduled = d.Profile
	d.Last, d.Transitions = c.last, c.count
	if !c.plan.automatic {
		d.Mode = "base"
	}
	if c.override != "" {
		d.Override = c.override
		d.Profile = c.override
		d.Mode = "manual"
		return d
	}
	if c.active == "" || d.Profile == c.active {
		return d
	}
	wait := c.dwell - t.Sub(c.since)
	if wait > 0 {
		d.Guard = "minimum dwell"
	}
	if left, ok := c.departed[d.Profile]; ok {
		if rest := c.cool - t.Sub(left); rest > 0 {
			if d.Guard != "" {
				d.Guard += " + "
			}
			d.Guard += "cooldown"
			wait = max(wait, rest)
		}
	}
	if wait > 0 {
		d.Profile = c.active
		d.Eligible = t.UTC().Add(wait)
		d.Remaining = wait.Round(time.Second).String()
	}
	return d
}
func (c *Controller) At(t time.Time) Decision { c.mu.Lock(); defer c.mu.Unlock(); return c.decision(t) }
func (c *Controller) Activate(t time.Time) Decision {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.decision(t)
	if d.Profile != c.active {
		if c.active != "" {
			c.departed[c.active] = t
			c.count++
			c.last = fmt.Sprintf("%s → %s · %s · %s", c.active, d.Profile, t.UTC().Format(time.RFC3339), d.Mode)
		}
		c.active = d.Profile
		c.since = t
	}
	return c.decision(t)
}
