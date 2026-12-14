package config

import (
	"fmt"
	"net/netip"
	"regexp"
)

type Sinks struct {
	File     string `json:"file"`
	Format   string `json:"format"`
	MaxBytes int64  `json:"max_bytes"`
	Telnet   string `json:"telnet"`
	Station  string `json:"station"`
}

func (s Sinks) Validate() error {
	if s.Format != "ndjson" && s.Format != "adif" {
		return fmt.Errorf("sink format must be ndjson or adif")
	}
	if s.MaxBytes < 1 {
		return fmt.Errorf("sink max_bytes must be positive")
	}
	if s.Telnet != "" {
		a, e := netip.ParseAddrPort(s.Telnet)
		if e != nil || !a.Addr().Unmap().IsLoopback() {
			return fmt.Errorf("telnet must use a literal loopback IP:port")
		}
		if !regexp.MustCompile("^[A-Z0-9/]{3,16}$").MatchString(s.Station) {
			return fmt.Errorf("set a valid uppercase station callsign for telnet")
		}
	}
	return nil
}
