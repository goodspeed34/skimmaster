package router

import "testing"

func TestAFOffset(t *testing.T) {
	for _, tc := range []struct {
		hz    uint32
		lsb   bool
		valid bool
	}{{7104000, false, false}, {7104000, true, true}, {7096000, false, true}, {7096000, true, false}} {
		off, err := AFOffset(tc.hz, 7100000, 12000, tc.lsb)
		if (err == nil) != tc.valid || err == nil && int64(off) != int64(tc.hz)-7100000 {
			t.Fatal(tc, off, err)
		}
	}
}
