package config

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"skimmaster/internal/schedule"
	"strconv"
	"strings"
	"time"
)

type Duration struct{ time.Duration }

func (d *Duration) UnmarshalText(b []byte) error {
	v, e := time.ParseDuration(string(b))
	d.Duration = v
	return e
}

func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

type Config struct {
	CWCopies       int             `json:"cw_copies,omitempty"`
	Schema         int             `json:"schema,omitempty"`
	Directory      string          `json:"-"`
	Receiver       *Receiver       `json:"receiver,omitempty"`
	TimeReference  string          `json:"time_reference"`
	Profiles       []Profile       `json:"profiles"`
	SchedulePaused bool            `json:"schedule_paused,omitempty"`
	Schedule       []schedule.Rule `json:"schedule"`
	MinDwell       Duration        `json:"schedule_min_dwell"`
	Cooldown       Duration        `json:"schedule_cooldown"`
	DedupWindow    Duration        `json:"dedup_window"`
	Sinks          Sinks           `json:"sinks"`
	WebAddr        string          `json:"web_addr"`
	WebAuth        bool            `json:"web_auth"`
	Decoders       []Decoder       `json:"decoders"`
	Address        string          `json:"address"`
	Frequency      uint32          `json:"frequency"`
	Streams        []string        `json:"streams"`
	IQFormat       string          `json:"iq_format"`
	AFFormat       string          `json:"af_format"`
	AFRate         uint32          `json:"af_rate"`
	Sideband       string          `json:"sideband"`
	ConnectTimeout Duration        `json:"connect_timeout"`
	ReadTimeout    Duration        `json:"read_timeout"`
	InitialDelay   Duration        `json:"initial_delay"`
	MaxDelay       Duration        `json:"max_delay"`
	IQQueue        int             `json:"iq_queue"`
	AFQueue        int             `json:"af_queue"`
	FFTQueue       int             `json:"fft_queue"`
}

func Default() Config {
	return Config{
		Sinks:     Sinks{Format: "ndjson", MaxBytes: 10485760},
		WebAddr:   "127.0.0.1:8080",
		Address:   "127.0.0.1:5555",
		Frequency: 7100000, Streams: []string{"IQ", "AF", "FFT"},
		IQFormat: "i16", AFFormat: "i16", AFRate: 12000, Sideband: "USB",
		ConnectTimeout: Duration{5 * time.Second}, ReadTimeout: Duration{10 * time.Second},
		InitialDelay: Duration{250 * time.Millisecond}, MaxDelay: Duration{30 * time.Second},
		IQQueue: 32, AFQueue: 32, FFTQueue: 2,
	}
}
func Load(path string) (Config, error) {
	f, e := os.Open(path)
	if e != nil {
		return Config{}, e
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	c := Default()
	ptr := &c
	if e = d.Decode(&ptr); e != nil {
		return Config{}, e
	}
	if ptr == nil || d.Decode(new(any)) != io.EOF {
		return Config{}, fmt.Errorf("expected one configuration object")
	}
	if c.Receiver != nil {
		c.Address = c.Receiver.Address
		c.Frequency = c.Receiver.Frequency
	}
	return c, c.Validate()
}
func (c Config) validateReceiver() error {
	host, port, e := net.SplitHostPort(c.Address)
	n, err := strconv.ParseUint(port, 10, 16)
	if e != nil || host == "" || err != nil || n == 0 || strings.ContainsAny(host, " /\t\n\\") || (strings.Contains(host, ":") && net.ParseIP(host) == nil) {
		return fmt.Errorf("invalid address %q: expected host:port", c.Address)
	}
	if c.Frequency == 0 {
		return fmt.Errorf("frequency must be positive")
	}
	if c.IQFormat != "i16" || c.AFFormat != "i16" {
		return fmt.Errorf("iq_format and af_format must be i16")
	}
	if c.AFRate < 8000 || c.AFRate > 48000 {
		return fmt.Errorf("af_rate must be 8000..48000")
	}
	if c.Sideband != "USB" && c.Sideband != "LSB" {
		return fmt.Errorf("sideband must be USB or LSB")
	}
	seen := map[string]bool{}
	if len(c.Streams) == 0 {
		return fmt.Errorf("streams cannot be empty")
	}
	for _, s := range c.Streams {
		if seen[s] || (s != "IQ" && s != "AF" && s != "FFT") {
			return fmt.Errorf("duplicate or unsupported stream %q", s)
		}
		seen[s] = true
	}
	for k, v := range map[string]int{"iq_queue": c.IQQueue, "af_queue": c.AFQueue, "fft_queue": c.FFTQueue} {
		if v < 1 || v > 256 {
			return fmt.Errorf("%s must be 1..256", k)
		}
	}
	if c.ConnectTimeout.Duration <= 0 || c.ReadTimeout.Duration <= 0 {
		return fmt.Errorf("connect_timeout and read_timeout must be positive")
	}
	if c.InitialDelay.Duration <= 0 || c.MaxDelay.Duration < c.InitialDelay.Duration || c.MaxDelay.Duration > 24*time.Hour {
		return fmt.Errorf("require 0 < initial_delay <= max_delay <= 24h")
	}
	if err := c.Sinks.Validate(); err != nil {
		return err
	}
	return validateDecoders(c.Decoders, seen)
}
