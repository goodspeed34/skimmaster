package schedule

import (
	"testing"
	"time"
)

func TestWeekly(t *testing.T) {
	names := map[string]bool{"night": true}
	rules := []Rule{{"night", []string{"Sat"}, "22:00", "04:00"}}
	p, e := Compile(rules, names, "")
	if e != nil {
		t.Fatal(e)
	}
	start := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	for _, h := range []int{-1, 0, 3, 6, 7} {
		d := p.At(start.Add(time.Duration(h) * time.Hour).In(time.FixedZone("local", 3600)))
		if (d.Profile == "night") != (h >= 0 && h < 6) {
			t.Fatal(h, d)
		}
		if h == 0 && !d.Next.Equal(start.Add(6*time.Hour)) {
			t.Fatal(d)
		}
	}
	if _, e := Compile(append(rules, Rule{"night", []string{"Sun"}, "03:59", "06:00"}), names, ""); e == nil {
		t.Fatal("overlap")
	}
	m, e := Compile(rules, names, "base")
	if e != nil || m.At(start).Profile != "base" || !m.At(start).Next.IsZero() {
		t.Fatal(e)
	}
}
