package coverage

import (
	"fmt"
	"skimmaster/internal/router"
)

type Input struct {
	Type      string `json:"type"`
	Frequency uint32 `json:"frequency_hz"`
	Rate      uint32 `json:"sample_rate"`
	Width     uint32 `json:"bandwidth_hz"`
	Side      string `json:"sideband,omitempty"`
}

func (i Input) String() string {
	return fmt.Sprintf("%s %d Hz %s · %d Hz / %d S/s", i.Type, i.Frequency, i.Side, i.Width, i.Rate)
}
func (i Input) Window() router.Window {
	if i.Type == "IQ" {
		return router.Capture(i.Frequency, i.Rate)
	}
	return router.AudioWindow(i.Frequency, i.Width, i.Side)
}
func (i Input) Valid(rate uint32) bool {
	w := i.Window()
	if i.Frequency == 0 || w.Low < 2*router.MinRFHz || w.High > 2*router.MaxRFHz || i.Width == 0 {
		return false
	}
	if i.Type == "IQ" {
		return i.Side == "" && i.Width <= i.Rate && i.Rate <= rate && uint64(i.Rate)*4096 >= uint64(rate)
	}
	return i.Type == "AF" && (i.Side == "USB" || i.Side == "LSB") && i.Rate >= 8000 && i.Rate <= 48000 && i.Width >= 100 && i.Width <= 6000 && 2*(300+i.Width) < i.Rate
}
func (i Input) Match(center, rate uint32) string {
	if !i.Valid(rate) {
		return "unsupported input"
	}
	w, c := i.Window(), router.Capture(center, rate)
	if w.High < c.Low || w.Low > c.High {
		return "out of range"
	}
	if w.Low < c.Low || w.High > c.High {
		return "partial coverage"
	}
	return "in range"
}
