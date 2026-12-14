package channels

import (
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
	"skimmaster/internal/router"
	"testing"
)

func TestPlan(t *testing.T) {
	c := config.Default()
	d := config.Decoder{Enabled: true, Input: &coverage.Input{Type: "AF", Frequency: 14074000, Side: "USB", Rate: 12000, Width: 3000}}
	c.Decoders = []config.Decoder{d, d}
	p, v, e := Plan(c, 14100000, 1000000, 2, nil)
	if e != nil || len(p.List) != 2 || len(p.List[1].Users) != 2 || v.Decoders[0].Channel != v.Decoders[1].Channel {
		t.Fatal(e)
	}
	p, v, e = Plan(c, 7100000, 1000000, 2, nil)
	if e != nil || len(p.List) != 1 || v.Decoders[0].Enabled {
		t.Fatal(e)
	}
}

type sink struct{ n int }

func (s *sink) Offer(_ router.Source, b []byte) { s.n += len(b) }
func BenchmarkChannelDispatch(b *testing.B) {
	r := router.Router{"AF-2": {&sink{}, &sink{}}}
	src := router.Source{Generation: 1}
	buf := make([]byte, 4096)
	for b.Loop() {
		r.Dispatch("AF-2", src, buf)
	}
}
