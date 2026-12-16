// Package router centralizes conversions between RF frequencies and stream offsets.
package router

import "fmt"

// AFOffset converts a requested carrier to the signed offset used by EasySpyServ.
func AFOffset(carrier, center, rate uint32, lsb bool) (int32, error) {
	offset := int64(carrier) - int64(center)
	// EasySpyServ's default SSB passband spans 300 to 3000 Hz from the carrier.
	lo, hi := int64(300), int64(3000)
	if lsb {
		lo, hi = -hi, -lo
	}
	if 2*(offset+lo) < -int64(rate) || 2*(offset+hi) > int64(rate) {
		return 0, fmt.Errorf("AF passband for %d Hz outside %d Hz capture centered at %d Hz", carrier, rate, center)
	}
	return int32(offset), nil
}

// Project RF range is inclusive. Zero and negative references are invalid.
// Hardware may impose narrower tuning limits.
const (
	MinRFHz int64 = 1
	MaxRFHz int64 = 4_294_967_295
)

// IQHz adds a signed channel offset, checking before arithmetic.
func IQHz(center, offset int64) (int64, error) {
	if center < MinRFHz || center > MaxRFHz || offset < MinRFHz-center || offset > MaxRFHz-center {
		return 0, fmt.Errorf("invalid RF center %d or offset %d", center, offset)
	}
	return center + offset, nil
}

// AudioHz adds a nonnegative tone for USB and subtracts it for LSB.
func AudioHz(carrier, tone int64, sideband string) (int64, error) {
	if tone < 0 {
		return 0, fmt.Errorf("negative audio tone")
	}
	switch sideband {
	case "USB":
	case "LSB":
		tone = -tone
	default:
		return 0, fmt.Errorf("invalid sideband %q", sideband)
	}
	return IQHz(carrier, tone)
}

type Window struct{ Low, High int64 }

// Use twice-Hz endpoints so odd rates cannot round out of capture.
func Capture(center, rate uint32) Window {
	return Window{2*int64(center) - int64(rate), 2*int64(center) + int64(rate)}
}
func AudioWindow(hz, width uint32, side string) Window {
	a, b := int64(300), int64(width)+300
	if side == "LSB" {
		a, b = -b, -a
	}
	return Window{2 * (int64(hz) + a), 2 * (int64(hz) + b)}
}
func (w Window) String() string {
	return fmt.Sprintf("%.1f–%.1f Hz", float64(w.Low)/2, float64(w.High)/2)
}
func CarrierOffset(hz, center uint32) uint32 { return uint32(int64(hz) - int64(center)) }

// CWDisplayKHz rounds positive RF to the nearest 100 Hz, with ties up.
// The returned display key never replaces the measured RF in a spot.
func CWDisplayKHz(hz int64) string {
	tenths := (hz + 50) / 100
	return fmt.Sprintf("%d.%d", tenths/10, tenths%10)
}

// BandLabel identifies common amateur tuning ranges for display only.
// These names are not regional operating limits or activation rules.
func BandLabel(hz uint32) string {
	for _, b := range []struct {
		low, high uint32
		label     string
	}{
		{1800000, 2000000, "160 m"}, {3500000, 4000000, "80 m"}, {5250000, 5450000, "60 m"},
		{7000000, 7300000, "40 m"}, {10100000, 10150000, "30 m"}, {14000000, 14350000, "20 m"},
		{18068000, 18168000, "17 m"}, {21000000, 21450000, "15 m"}, {24890000, 24990000, "12 m"},
		{28000000, 29700000, "10 m"}, {50000000, 54000000, "6 m"}, {144000000, 148000000, "2 m"},
		{420000000, 450000000, "70 cm"},
	} {
		if hz >= b.low && hz <= b.high {
			return b.label
		}
	}
	return "Custom"
}

// MHzSpan preserves half-Hz edges for odd sample rates and filter widths.
func (w Window) MHzSpan() string {
	digits := 6
	if w.Low%2 != 0 || w.High%2 != 0 {
		digits = 7
	}
	return fmt.Sprintf("%.*f – %.*f", digits, float64(w.Low)/2e6, digits, float64(w.High)/2e6)
}
