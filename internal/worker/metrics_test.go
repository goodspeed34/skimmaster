//go:build realdecoders

package worker

import (
	"math"
	"os"
	"strings"
	"testing"
)

func TestDigitalTiming(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/signals/tones.txt")
	if err != nil {
		t.Fatal(err)
	}
	for i, mode := range []string{"FT8", "FT4"} {
		n := []int{1920, 576}[i]
		x := make([]float64, 180000/(i+1))
		pos := 6000 + 2880
		phase := 0.
		for _, tone := range strings.Fields(string(raw))[i] {
			for range n {
				x[pos] = math.Sin(phase)
				pos++
				phase += 2 * math.Pi * (1000./12000 + float64(tone-'0')/float64(n))
			}
		}
		rows := native(t, mode, samples(x), "2026-12-08T08:00:00Z")
		if len(rows) != 1 || rows[0].DT == nil || rows[0].SNR == nil {
			t.Fatal(mode, rows)
		}
		t.Log(mode, *rows[0].DT, *rows[0].SNR)
		if math.Abs(*rows[0].DT-.24) > .09 {
			t.Error(mode, "DT")
		}
	}
}
