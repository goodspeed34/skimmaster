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
