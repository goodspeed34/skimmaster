package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"skimmaster/internal/coverage"
	"slices"
	"time"
)

type Receiver struct {
	ExtGain   *int     `json:"extio_gain_index,omitempty"`
	ExtAGC    *int     `json:"extio_agc_index,omitempty"`
	Mode      string   `json:"mode"`
	Address   string   `json:"address"`
	Control   string   `json:"control_addr"`
	Command   string   `json:"command"`
	Device    string   `json:"device"`
	Frequency uint32   `json:"frequency_hz"`
	Rate      uint32   `json:"sample_rate"`
	Max       int      `json:"max_clients"`
	Startup   Duration `json:"startup_timeout"`
	Stall     Duration `json:"stall_timeout"`
	Grace     Duration `json:"shutdown_grace"`
	File      string   `json:"file,omitempty"`
	DLL       string   `json:"dll,omitempty"`
	Host      string   `json:"extio_host,omitempty"`
	Upstream  string   `json:"upstream,omitempty"`
}

func DefaultReceiver() Receiver {
	return Receiver{Mode: "managed", Address: "127.0.0.1:5555", Control: "127.0.0.1:5556", Command: "easyspyserv", Device: "tone", Frequency: 14100000, Rate: 1000000, Max: 16, Startup: Duration{15 * time.Second}, Stall: Duration{30 * time.Second}, Grace: Duration{2 * time.Second}}
}
func (r *Receiver) UnmarshalJSON(b []byte) error {
	type raw Receiver
	v := DefaultReceiver()
	v.Control = ""
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode((*raw)(&v)); err != nil {
		return err
	}
	*r = v
	return nil
}
func (c Config) station() error {
	if c.Schema < 0 || c.Schema > 1 {
		return fmt.Errorf("unsupported schema")
	}
	r := c.Receiver
	if r == nil {
		for _, d := range c.Decoders {
			if d.Input != nil {
				return fmt.Errorf("input requires receiver")
			}
		}
		return nil
	}
	if r.Mode != "managed" && r.Mode != "external" || r.Rate < 8000 || r.Frequency == 0 || r.Max < 1 || r.Max > 64 || r.Startup.Duration <= 0 || r.Stall.Duration <= 0 || r.Grace.Duration <= 0 {
		return fmt.Errorf("invalid receiver limits")
	}
	if r.ExtGain != nil && (r.Mode != "managed" || r.Device != "extio" || *r.ExtGain < 0 || *r.ExtGain >= 128) || r.ExtAGC != nil && (r.Mode != "managed" || r.Device != "extio" || *r.ExtAGC < 0 || *r.ExtAGC >= 16) {
		return fmt.Errorf("invalid ExtIO control index")
	}
	if r.Mode == "managed" {
		for _, a := range []string{r.Address, r.Control} {
			p, e := netip.ParseAddrPort(a)
			if e != nil || !p.Addr().IsLoopback() || p.Port() == 0 {
				return fmt.Errorf("managed listener must use literal loopback IP:port")
			}
		}
		if r.Address == c.WebAddr || r.Control == c.WebAddr {
			return fmt.Errorf("receiver and web listeners conflict")
		}
		if r.Command == "" || r.Address == r.Control || !slices.Contains([]string{"tone", "wav", "rtl", "rtl_tcp", "extio", "hackrf"}, r.Device) || r.Device == "wav" && r.File == "" || r.Device == "extio" && (r.DLL == "" || r.Host == "") {
			return fmt.Errorf("invalid managed receiver settings")
		}
	}
	centers := []uint32{r.Frequency}
	for _, p := range c.Profiles {
		if p.Decoders != nil || p.Address != "" || p.Sideband != "" {
			return fmt.Errorf("channel profiles only select frequency")
		}
		if p.Frequency != nil {
			centers = append(centers, *p.Frequency)
		}
	}
	for _, center := range centers {
		keys := map[coverage.Input]bool{}
		for _, d := range c.Decoders {
			if d.Input == nil || d.Input.Type != d.Stream() || !d.Input.Valid(r.Rate) {
				return fmt.Errorf("%s: invalid channel input", d.ID)
			}
			if d.Enabled && d.Input.Match(center, r.Rate) == "in range" {
				keys[*d.Input] = true
			}
		}
		n := len(keys)
		if slices.Contains(c.Streams, "FFT") {
			n++
		}
		if n > 64 || r.Mode == "managed" && n > r.Max {
			return fmt.Errorf("receiver needs %d channels at %d Hz", n, center)
		}
	}
	return nil
}
