// Package schedule evaluates weekly UTC windows. The end minute is exclusive.
package schedule

import (
	"fmt"
	"strings"
	"time"
)

const week = 7 * 24 * 60

type Rule struct {
	Profile string   `json:"profile"`
	Days    []string `json:"days"`
	Start   string   `json:"start"`
	End     string   `json:"end"`
}
type Plan struct {
	names     map[string]bool
	slots     [week]string
	manual    string
	automatic bool
}
type Decision struct {
	Profile, Mode, NextProfile       string
	Next                             time.Time
	Scheduled, Override, Guard, Last string
	Eligible                         time.Time
	Remaining                        string
	Transitions                      uint64
}

func minutes(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, fmt.Errorf("expected HH:MM UTC, got %q", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}
func Compile(rules []Rule, profiles map[string]bool, manual string) (*Plan, error) {
	p := &Plan{names: map[string]bool{"base": true}, manual: manual, automatic: len(rules) > 0 && manual == ""}
	for name, ok := range profiles {
		p.names[name] = ok
	}
	if manual != "" && manual != "base" && !profiles[manual] {
		return nil, fmt.Errorf("unknown manual profile %q", manual)
	}
	for i := range p.slots {
		p.slots[i] = "base"
	}
	for _, r := range rules {
		if !profiles[r.Profile] {
			return nil, fmt.Errorf("unknown scheduled profile %q", r.Profile)
		}
		a, e := minutes(r.Start)
		if e != nil {
			return nil, e
		}
		b, e := minutes(r.End)
		if e != nil {
			return nil, e
		}
		if a == b {
			return nil, fmt.Errorf("empty window for %s", r.Profile)
		}
		if b < a {
			b += 1440
		}
		days := r.Days
		if len(days) == 0 {
			days = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
		}
		for _, name := range days {
			day, ok := map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}[strings.ToLower(name)]
			if !ok {
				return nil, fmt.Errorf("invalid weekday %q", name)
			}
			for j := a; j < b; j++ {
				k := (day*1440 + j) % week
				if p.slots[k] != "base" {
					return nil, fmt.Errorf("overlap between %s and %s", p.slots[k], r.Profile)
				}
				p.slots[k] = r.Profile
			}
		}
	}
	return p, nil
}
func (p *Plan) At(now time.Time) Decision {
	if !p.automatic {
		name := p.manual
		if name == "" {
			name = "base"
		}
		return Decision{Profile: name, Mode: "manual"}
	}
	t := now.UTC().Truncate(time.Minute)
	k := int(t.Weekday())*1440 + t.Hour()*60 + t.Minute()
	d := Decision{Profile: p.slots[k], Mode: "automatic"}
	for i := 1; i < week; i++ {
		next := p.slots[(k+i)%week]
		if next != d.Profile {
			d.NextProfile = next
			d.Next = t.Add(time.Duration(i) * time.Minute)
			break
		}
	}
	return d
}
func (d Decision) Upcoming() string {
	if d.Next.IsZero() {
		return "—"
	}
	return d.Next.Format("Mon 15:04 UTC") + " → " + d.NextProfile
}
