// Package presets provides editable receive-only HF starting points.
package presets

import "skimmaster/internal/coverage"

type Preset struct {
	Band, Mode string
	Input      coverage.Input
}

// Digital dial frequencies follow WSJT-X FrequencyList.cpp (967c85a).
// Zero omits a mode without a common worldwide dial on that band.
func HF() []Preset {
	var out []Preset
	for _, b := range []struct {
		band               string
		cw, ft8, ft4, wspr uint32
	}{
		{"160m", 1830000, 1840000, 0, 1836600},
		{"80m", 3535000, 3573000, 3575000, 3568600},
		{"60m", 5358500, 5357000, 5357000, 0},
		{"40m", 7035000, 7074000, 7047500, 7038600},
		{"30m", 10120000, 10136000, 10140000, 10138700},
		{"20m", 14035000, 14074000, 14080000, 14095600},
		{"17m", 18085000, 18100000, 18104000, 18104600},
		{"15m", 21035000, 21074000, 21140000, 21094600},
		{"12m", 24910000, 24915000, 24919000, 24924600},
		{"10m", 28035000, 28074000, 28180000, 28124600},
	} {
		width := uint32(70000)
		switch b.band {
		case "60m":
			width = 15000
		case "30m", "17m", "12m", "160m":
			width = 40000
		}
		out = append(out, Preset{b.band, "CW", coverage.Input{Type: "IQ", Frequency: b.cw, Rate: 80000, Width: width}})
		for _, d := range []struct {
			mode string
			hz   uint32
		}{{"FT8", b.ft8}, {"FT4", b.ft4}, {"WSPR", b.wspr}} {
			if d.hz != 0 {
				out = append(out, Preset{b.band, d.mode, coverage.Input{Type: "AF", Frequency: d.hz, Side: "USB", Rate: 12000, Width: 3000}})
			}
		}
	}
	return out
}
