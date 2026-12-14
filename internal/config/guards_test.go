package config

import (
	"testing"
	"time"
)

func TestGuardLimits(t *testing.T) {
	c := Default()
	if c.MinDwell.Duration != 0 || c.Cooldown.Duration != 0 {
		t.Fatal("defaults")
	}
	for _, d := range []*Duration{&c.MinDwell, &c.Cooldown} {
		for _, v := range []time.Duration{-1, 25 * time.Hour, 24 * time.Hour} {
			d.Duration = v
			if (c.Validate() == nil) != (v == 24*time.Hour) {
				t.Fatal(v)
			}
		}
	}
}
