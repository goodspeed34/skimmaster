package schedule

import (
	"testing"
	"time"
)

func TestGuards(t *testing.T) {
	p, e := Compile([]Rule{{"day", nil, "00:01", "00:04"}, {"other", nil, "00:05", "00:06"}}, map[string]bool{"day": true, "other": true}, "base")
	if e != nil {
		t.Fatal(e)
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := NewController(p, 2*time.Minute, 10*time.Minute)
	if c.Activate(start).Override != "base" || c.At(start.Add(time.Minute)).Scheduled != "day" {
		t.Fatal("pin")
	}
	c.Resume()
	c.Resume()
	at := func(m int) Decision { return c.Activate(start.Add(time.Duration(m) * time.Minute)) }
	if d := at(1); d.Guard != "minimum dwell" || d.Profile != "base" {
		t.Fatal(d)
	}
	if d := at(3); d.Profile != "day" || d.Transitions != 1 {
		t.Fatal(d)
	}
	if d := at(4); d.Guard != "minimum dwell + cooldown" || !d.Eligible.Equal(start.Add(13*time.Minute)) {
		t.Fatal(d)
	}
	if d := at(5); d.Profile != "other" {
		t.Fatal(d)
	}
	if d := at(8); d.Guard != "cooldown" {
		t.Fatal(d)
	}
	if d := at(13); d.Profile != "base" || d.Transitions != 3 {
		t.Fatal(d)
	}
	c = NewController(p, 7*time.Minute, 0)
	c.Activate(start)
	c.Resume()
	at(1)
	if at(8).Transitions != 0 {
		t.Fatal("expired window replayed")
	}
}
func BenchmarkController(b *testing.B) {
	p, _ := Compile([]Rule{{"day", nil, "01:00", "12:00"}}, map[string]bool{"day": true}, "")
	c := NewController(p, 0, 0)
	t := time.Now()
	c.Activate(t)
	for b.Loop() {
		c.At(t)
	}
}
