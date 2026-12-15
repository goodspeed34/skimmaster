package presets

import "testing"

func TestHF(t *testing.T) {
	seen := map[string]uint32{}
	for _, p := range HF() {
		k := p.Band + p.Mode
		if !p.Input.Valid(96000) || seen[k] != 0 {
			t.Fatal(p)
		}
		seen[k] = p.Input.Frequency
	}
	if seen["15mFT4"] != 21140000 || seen["15mFT8"] != 21074000 || seen["15mWSPR"] != 21094600 || seen["15mCW"] != 21035000 {
		t.Fatal(seen)
	}
}
