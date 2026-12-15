package config

import (
	"encoding/json"
	"fmt"
	"skimmaster/internal/coverage"
	"strings"
	"time"
)

type Decoder struct {
	Adapter       string          `json:"-"`
	Native        bool            `json:"-"`
	Name          string          `json:"name,omitempty"`
	Input         *coverage.Input `json:"input,omitempty"`
	Channel       string          `json:"-"`
	Eligibility   string          `json:"-"`
	ID            string          `json:"id"`
	Mode          string          `json:"mode"`
	Enabled       bool            `json:"enabled"`
	Command       string          `json:"command"`
	Args          []string        `json:"args"`
	QueueCapacity int             `json:"queue_capacity"`
	WriteTimeout  Duration        `json:"write_timeout"`
}

func (d *Decoder) UnmarshalJSON(data []byte) error {
	type plain Decoder
	v := plain{QueueCapacity: 16, WriteTimeout: Duration{10 * time.Second}}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	*d = Decoder(v)
	return nil
}
func (d Decoder) Stream() string {
	if d.Mode == "CW" {
		return "IQ"
	}
	return "AF"
}
func validateDecoders(ds []Decoder, streams map[string]bool) error {
	ids := map[string]bool{}
	for _, d := range ds {
		if strings.TrimSpace(d.ID) == "" || ids[d.ID] {
			return fmt.Errorf("empty or duplicate decoder ID %q", d.ID)
		}
		ids[d.ID] = true
		if d.Mode != "FT4" && d.Mode != "CW" && d.Mode != "FT8" && d.Mode != "SSTV" && d.Mode != "WSPR" {
			return fmt.Errorf("%s: unsupported mode %q", d.ID, d.Mode)
		}
		if d.Command == "" && d.Input != nil && d.Mode != "SSTV" {
			if len(d.Args) > 0 || d.Mode != "CW" && (d.Input.Rate != 12000 || d.Input.Width > 5500) {
				return fmt.Errorf("%s: automatic adapters require empty arguments and 12000 Hz audio up to 5500 Hz wide", d.ID)
			}
		} else if strings.TrimSpace(d.Command) == "" || strings.ContainsRune(d.Command, 0) {
			return fmt.Errorf("%s: invalid command", d.ID)
		}
		for _, a := range d.Args {
			if strings.ContainsRune(a, 0) {
				return fmt.Errorf("%s: invalid argument", d.ID)
			}
		}
		if d.QueueCapacity < 1 || d.QueueCapacity > 256 || d.WriteTimeout.Duration <= 0 {
			return fmt.Errorf("%s: require queue_capacity 1..256 and positive write_timeout", d.ID)
		}
		if d.Enabled && !streams[d.Stream()] {
			return fmt.Errorf("%s requires %s", d.ID, d.Stream())
		}
	}
	return nil
}
