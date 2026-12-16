package schedule

import (
	"testing"
	"time"
)

func TestReplace(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	p, _ := Compile(nil, map[string]bool{"a": true}, "a")
	c := NewController(p, 0, 0)
	c.Activate(t0)
	q, _ := Compile(nil, map[string]bool{"a": true}, "")
	c.Replace(q, time.Hour, 0)
	if c.Pin("bogus") || c.At(t0).Override != "a" {
		t.Fatal("override")
	}
	c.Resume()
	if c.At(t0).Guard == "" {
		t.Fatal("lost dwell")
	}
	empty, _ := Compile(nil, nil, "")
	c.Replace(empty, time.Hour, 0)
	if d := c.Activate(t0); d.Profile != "base" || d.Transitions != 1 || len(c.departed) != 0 {
		t.Fatal(d)
	}
}
