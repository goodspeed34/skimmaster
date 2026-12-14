package router

import (
	"math"
	"testing"
)

func TestRF(t *testing.T) {
	for _, tc := range []struct {
		side              string
		ref, offset, want int64
	}{
		{"", 7100000, 700, 7100700}, {"", 7100000, -700, 7099300}, {"USB", 14074000, 1500, 14075500}, {"LSB", 7074000, 1500, 7072500},
		{"", 1, 0, 1}, {"", 1, -1, 0}, {"", MaxRFHz, 0, MaxRFHz}, {"", MaxRFHz, 1, 0}, {"LSB", 700, 700, 0}, {"USB", 7100000, -700, 0}, {"", 0, 700, 0}, {"", -1, 2, 0}, {"", 7100000, math.MaxInt64, 0}, {"", 7100000, math.MinInt64, 0}, {"AM", 5, 1, 0}, {"USB", 1, 0, 1}, {"LSB", 1, math.MaxInt64, 0},
	} {
		v, e := IQHz(tc.ref, tc.offset)
		if tc.side != "" {
			v, e = AudioHz(tc.ref, tc.offset, tc.side)
		}
		if v != tc.want || (e != nil) != (tc.want == 0) {
			t.Fatal(tc, v, e)
		}
	}
}

type count int

func (n *count) Offer(_ Source, b []byte) { *n += count(len(b)) }
func BenchmarkFanout(b *testing.B) {
	var a, c count
	r := Router{"AF": {&a, &c}}
	data := make([]byte, 4096)
	for b.Loop() {
		r.Dispatch("AF", Source{Generation: 1}, data)
	}
}
