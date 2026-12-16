package setup

import (
	"bytes"
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
	"strings"
	"testing"
)

func TestPresetSpansIndependentOfTuning(t *testing.T) {
	c := config.Default()
	r := config.DefaultReceiver()
	c.Receiver = &r
	c.Decoders = []config.Decoder{
		{ID: "ft", Mode: "FT8", Input: &coverage.Input{Type: "AF", Frequency: 14074000, Side: "USB", Width: 3000, Rate: 12000}},
		{ID: "cw", Mode: "CW", Input: &coverage.Input{Type: "IQ", Frequency: 7035000, Width: 70000, Rate: 80000}},
		{ID: "lsb", Mode: "SSTV", Input: &coverage.Input{Type: "AF", Frequency: 14230000, Side: "LSB", Width: 2700, Rate: 12000}},
	}
	for _, center := range []uint32{7100000, 14100000} {
		r.Frequency = center
		var b bytes.Buffer
		if err := editorPage.Execute(&b, draft{Config: c}); err != nil {
			t.Fatal(err)
		}
		html := b.String()
		for _, v := range []string{"40 m", "20 m", "7.000000 – 7.070000", "14.074300 – 14.077300", "14.227000 – 14.229700"} {
			if !strings.Contains(html, v) {
				t.Error(v)
			}
		}
		if strings.Contains(html, "In range") || strings.Contains(html, "Other frequencies") || strings.Index(html, "name=\"use1\"") > strings.Index(html, "name=\"use0\"") {
			t.Fatal("unstable preset order")
		}
	}
}
