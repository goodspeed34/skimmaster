package config

import (
	"testing"
	"time"
)

func TestProfiles(t *testing.T) {
	c, e := Load("../../configs/schedule.example.json")
	if e != nil {
		t.Fatal(e)
	}
	d, e := c.Target("day")
	if e != nil || !d.Decoders[1].Enabled || d.Decoders[0].Enabled || !c.Decoders[0].Enabled || d.Address == c.Address {
		t.Fatal(d, e)
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.DedupWindow.Duration = -time.Second },
		func(c *Config) { c.Profiles[0].Address = "bad" },
		func(c *Config) { c.Profiles[0].Decoders = []string{"missing"} },
		func(c *Config) { c.Profiles[0].Sideband = "AM" },
		func(c *Config) { c.Profiles[0].Name = "base" },
		func(c *Config) { c.TimeReference = "bad" },
	} {
		v, err := Load("../../configs/schedule.example.json")
		if err != nil {
			t.Fatal(err)
		}
		change(&v)
		if v.Validate() == nil {
			t.Fatal(v)
		}
	}
}
