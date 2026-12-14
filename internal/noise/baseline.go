// Package noise classifies relative changes in decoder-reported input levels.
// Readings alone cannot identify an RF source.
package noise

import (
	"math"
	"slices"
)

type Result struct {
	Baseline, MAD, Delta float64
	State                string
}

func median(a []float64) float64 {
	slices.Sort(a)
	n := len(a)
	if n%2 == 0 {
		return a[n/2-1]/2 + a[n/2]/2
	}
	return a[n/2]
}

// Analyze reads newest-first samples. Replay a bounded history so classification
// depends on sample count rather than how often a browser requests a snapshot.
func Analyze(a []float64) Result {
	if len(a) > 120 {
		a = a[:120]
	}
	r := Result{State: "warming"}
	var scratch [120]float64
	pending, count := "", 0
	for i := len(a) - 9; i >= 0; i-- {
		history := a[i+1:]
		b := scratch[:len(history)]
		copy(b, history)
		r.Baseline = median(b)
		for j, x := range history {
			b[j] = math.Abs(x - r.Baseline)
		}
		r.MAD = median(b)
		r.Delta = a[i] - r.Baseline
		if r.State == "warming" {
			r.State = "nominal"
		}
		threshold := math.Max(3, 3*r.MAD)
		next := "nominal"
		switch {
		case r.Delta >= math.Max(9, 6*r.MAD) && a[i]-a[i+1] >= 6:
			r.State = "spike"
			count = 0
			continue
		case r.State == "spike" && r.Delta >= 6:
			next = "spike"
		case r.Delta >= threshold || r.State == "elevated" && r.Delta >= 2:
			next = "elevated"
		case r.Delta <= -threshold || r.State == "quiet" && r.Delta <= -2:
			next = "quiet"
		}
		if next != pending {
			pending = next
			count = 0
		}
		count++
		if count >= 3 {
			r.State = next
		}
	}
	return r
}
