//go:build realdecoders

package worker

import (
	"math"
	"strings"
	"testing"
)

// Two independent keyed stations share the passband. Neither uses DE.
func TestDirectedCQSignals(t *testing.T) {
	const rate = 80000
	const dit = 4800
	iq := make([]float64, 2*rate*38)
	code := map[rune]string{'C': "-.-.", 'Q': "--.-", 'D': "-..", 'X': "-..-", '2': "..---", '0': "-----", 'K': "-.-", '1': ".----", 'A': ".-", 'B': "-...", 'W': ".--", '9': "----.", 'Y': "-.--", 'Z': "--.."}
	for _, tx := range []struct {
		text string
		hz   float64
	}{{"CQ DX K1ABC K1ABC ", -1200}, {"CQ 20 W9XYZ W9XYZ ", 1800}} {
		pos := rate / 10
		for _, r := range strings.Repeat(tx.text, 4) {
			if r == ' ' {
				pos += 4 * dit
				continue
			}
			for _, mark := range code[r] {
				length := dit
				if mark == '-' {
					length *= 3
				}
				for j := 0; j < length && pos < len(iq)/2; j++ {
					phase := 2 * math.Pi * tx.hz * float64(pos) / rate
					gain := min(1., float64(min(j, length-j))/320)
					iq[2*pos] += math.Cos(phase) * gain
					iq[2*pos+1] += math.Sin(phase) * gain
					pos++
				}
				pos += dit
			}
			pos += 2 * dit
		}
	}
	expected := map[string]int64{"K1ABC": -1200, "W9XYZ": 1800}
	for _, r := range native(t, "CW", samples(iq), "2026-12-08T08:00:00Z") {
		hz, ok := expected[r.Callsign]
		if !ok || math.Abs(float64(*r.Offset-hz)) > 50 {
			t.Fatalf("unexpected spot %q at %d", r.Callsign, *r.Offset)
		}
		delete(expected, r.Callsign)
	}
	if len(expected) != 0 {
		t.Fatal("missing directed CQ", expected)
	}
}
