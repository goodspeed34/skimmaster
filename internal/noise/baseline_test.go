package noise

import "testing"

func TestLevels(t *testing.T) {
	history := make([]float64, 90)
	for i := range history {
		history[i] = -100
	}
	for _, tc := range []struct {
		latest []float64
		want   string
	}{
		{nil, "nominal"}, {[]float64{-96}, "nominal"}, {[]float64{-85}, "spike"},
		{[]float64{-100, -100, -85}, "spike"}, {[]float64{-100, -100, -100, -85}, "nominal"},
		{[]float64{-94, -95, -96, -97, -98, -99}, "elevated"}, {[]float64{-105, -105, -105}, "quiet"},
	} {
		got := Analyze(append(tc.latest, history...))
		if got.State != tc.want || got.Baseline != -100 {
			t.Fatal(tc, got)
		}
	}
	if Analyze(history[:8]).State != "warming" {
		t.Fatal("warmup")
	}
}
func BenchmarkAnalyze(b *testing.B) {
	a := make([]float64, 120)
	for b.Loop() {
		Analyze(a)
	}
}
