package setup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"skimmaster/internal/config"
	"time"
)

func Lock(dir string) (*os.File, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	f, e := lock(filepath.Join(dir, "station.lock"))
	if e != nil {
		return nil, fmt.Errorf("cannot lock station directory: %w", e)
	}
	if e = os.MkdirAll(filepath.Join(dir, "logs"), 0700); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
func save(dir, name string, v any) error {
	f, e := os.CreateTemp(dir, ".station-*")
	if e != nil {
		return e
	}
	path := f.Name()
	defer os.Remove(path)
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if e = enc.Encode(v); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if _, isConfig := v.(config.Config); isConfig {
		if _, e = config.Load(path); e != nil {
			return e
		}
	}
	return os.Rename(path, filepath.Join(dir, name))
}
func Save(dir string, c config.Config) error { c.Schema = 1; return save(dir, "config.json", c) }
func State(dir, status string) error {
	return save(dir, "state.json", map[string]any{"schema": 1, "status": status, "utc": time.Now().UTC()})
}
func Resolve(dir string, c *config.Config) {
	c.Directory = dir
	fix := func(p *string) {
		if *p != "" && !filepath.IsAbs(*p) {
			*p = filepath.Join(dir, *p)
		}
	}
	if r := c.Receiver; r != nil {
		if r.Command != "@bundle" {
			fix(&r.Command)
		}
		fix(&r.File)
		fix(&r.Host)
		fix(&r.DLL)
	}
	for i := range c.Decoders {
		fix(&c.Decoders[i].Command)
	}
	fix(&c.Sinks.File)
}
