package coverage

import "testing"

func TestCoverage(t *testing.T) {
	a := Input{"AF", 14074000, 12000, 3000, "USB"}
	if a.Match(14075800, 3000) != "in range" || a.Match(14075801, 3000) != "partial coverage" || a.Match(7100000, 1000000) != "out of range" {
		t.Fatal(a)
	}
	a.Side = "LSB"
	if a.Match(14072200, 3000) != "in range" {
		t.Fatal(a)
	}
	q := Input{"IQ", 14035000, 80000, 70000, ""}
	if !q.Valid(1000000) || q.Valid(70000) || q.Match(14075000, 160000) != "in range" {
		t.Fatal(q)
	}
}
