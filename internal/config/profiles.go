package config

import (
	"fmt"
	"net/netip"
	"skimmaster/internal/schedule"
	"slices"
	"strings"
	"time"
)

type Profile struct {
	Name      string   `json:"name"`
	Address   string   `json:"address"`
	Frequency *uint32  `json:"frequency"`
	Sideband  string   `json:"sideband"`
	Decoders  []string `json:"decoders"`
}

func (c Config) Target(name string) (Config, error) {
	if name == "base" {
		return c, nil
	}
	for _, p := range c.Profiles {
		if p.Name != name {
			continue
		}
		if p.Address != "" {
			c.Address = p.Address
		}
		if p.Frequency != nil {
			c.Frequency = *p.Frequency
		}
		if p.Sideband != "" {
			c.Sideband = p.Sideband
		}
		if p.Decoders != nil {
			enabled := map[string]bool{}
			for _, id := range p.Decoders {
				if enabled[id] {
					return c, fmt.Errorf("duplicate decoder %q", id)
				}
				enabled[id] = true
			}
			c.Decoders = slices.Clone(c.Decoders)
			for i, d := range c.Decoders {
				c.Decoders[i].Enabled = enabled[d.ID]
				delete(enabled, d.ID)
			}
			if len(enabled) > 0 {
				return c, fmt.Errorf("unknown decoders %v", enabled)
			}
		}
		return c, nil
	}
	return c, fmt.Errorf("unknown profile %q", name)
}
func (c Config) Plan(manual string) (*schedule.Plan, error) {
	names := map[string]bool{}
	for _, p := range c.Profiles {
		if strings.TrimSpace(p.Name) == "" || p.Name == "base" || names[p.Name] {
			return nil, fmt.Errorf("invalid or duplicate profile %q", p.Name)
		}
		names[p.Name] = true
		target, e := c.Target(p.Name)
		if e != nil {
			return nil, e
		}
		if e = target.validateReceiver(); e != nil {
			return nil, fmt.Errorf("profile %s: %w", p.Name, e)
		}
	}
	plan, err := schedule.Compile(c.Schedule, names, manual)
	if err == nil && c.SchedulePaused {
		return schedule.Compile(nil, names, manual)
	}
	return plan, err
}
func (c Config) Validate() error {
	if c.CWCopies < 0 || c.CWCopies > 3 {
		return fmt.Errorf("CW confirmation requires one, two or three copies")
	}
	if err := c.station(); err != nil {
		return err
	}
	for name, d := range map[string]Duration{"schedule_min_dwell": c.MinDwell, "schedule_cooldown": c.Cooldown} {
		if d.Duration < 0 || d.Duration > 24*time.Hour {
			return fmt.Errorf("%s must be between 0 and 24h", name)
		}
	}
	if c.TimeReference != "" {
		a, err := netip.ParseAddrPort(c.TimeReference)
		if err != nil || a.Port() == 0 {
			return fmt.Errorf("time_reference requires a literal IP:port")
		}
	}
	if c.DedupWindow.Duration < 0 || c.DedupWindow.Duration > 24*time.Hour {
		return fmt.Errorf("dedup_window must be between 0 and 24h")
	}
	if err := c.validateReceiver(); err != nil {
		return err
	}
	if len(c.Schedule) == 0 && len(c.Profiles) == 0 {
		return nil
	}
	_, err := c.Plan("")
	return err
}
