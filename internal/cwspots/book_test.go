package cwspots

import (
	"testing"
	"time"
)

func TestBoundedFrequencyHistory(t *testing.T) {
	var b Book[int]
	for i := 0; i < Limit+1; i++ {
		if !b.Observe(7000000+int64(i)*100, "K1ABC", time.Time{}, i) {
			t.Fatal(i)
		}
	}
	for i := 0; i < 500; i++ {
		if b.Observe(7000101, "k1abc", time.Time{}, i) {
			t.Fatal("repeat")
		}
	}
	rows := b.Snapshot()
	if len(rows) != Limit || rows[Limit-1].Hits != 501 || rows[Limit-1].Latest != 499 {
		t.Fatal("retention")
	}
	if !b.Observe(7000000, "K1ABC", time.Time{}, 1) {
		t.Fatal("evicted entry suppressed")
	}
}
