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
