// Package bundle resolves automatic adapters and probes trusted setup directories.
package bundle

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"skimmaster/internal/config"
)

func Root() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(p)
}
func Binary(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
func Name(mode string) string {
	switch mode {
	case "CW":
		return "skimmaster-cw"
	case "FT8", "FT4":
		return "skimmaster-ft8"
	case "WSPR":
		return "skimmaster-wspr"
	}
	return ""
}

type Item struct {
	Path, Source, SHA256, Version, Engine string
	Verified                              bool
}

func Digest(p string) (string, error) {
	f, e := os.Open(p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	return fmt.Sprintf("%x", h.Sum(nil)), e
}

func inspect(p, source string) (Item, error) {
	i := Item{Path: p, Source: source}
	st, e := os.Stat(p)
	if e != nil {
		return i, e
	}
	if !st.Mode().IsRegular() || runtime.GOOS != "windows" && st.Mode()&0111 == 0 {
		return i, fmt.Errorf("%s is not executable", p)
	}
	i.SHA256, e = Digest(p)
	if e != nil {
		return i, e
	}
	f, e := os.Open(filepath.Join(filepath.Dir(p), "decoders.json"))
	if errors.Is(e, os.ErrNotExist) {
		return i, nil
	}
	if e != nil {
		return i, e
	}
	defer f.Close()
	var manifest map[string]Item
	raw, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil || len(raw) > 65536 || json.Unmarshal(raw, &manifest) != nil {
		return i, fmt.Errorf("invalid decoder manifest in %s", filepath.Dir(p))
	}
	m := manifest[filepath.Base(p)]
	if m.SHA256 != i.SHA256 || m.Version != "0.1.0" || m.Engine == "" {
		return i, fmt.Errorf("decoder checksum or version mismatch: %s", p)
	}
	i.Version, i.Engine, i.Verified = m.Version, m.Engine, true
	return i, nil
}
func Find(root, state, mode, explicit string) (Item, error) {
	if explicit != "" {
		p, e := exec.LookPath(explicit)
		if e != nil {
			return Item{}, e
		}
		return Item{Path: p, Source: "explicit"}, nil
	}
	if Name(mode) == "" {
		return Item{}, fmt.Errorf("no adapter for %q", mode)
	}
	n := Binary(Name(mode))
	for _, d := range []struct{ base, sub string }{{root, "decoders"}, {state, "bin"}} {
		if d.base == "" {
			continue
		}
		p := filepath.Join(d.base, d.sub, n)
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			continue
		}
		return inspect(p, d.sub)
	}
	p, e := exec.LookPath(n)
	if e != nil {
		return Item{}, e
	}
	return inspect(p, "PATH")
}
func Configure(c *config.Config) error {
	if r := c.Receiver; r != nil && r.Mode == "managed" && r.Command == "@bundle" {
		if Root() == "" {
			return errors.New("cannot locate bundled receiver")
		}
		r.Command = filepath.Join(Root(), Binary("easyspyserv"))
		if _, err := exec.LookPath(r.Command); err != nil {
			return fmt.Errorf("bundled EasySpyServ: %w", err)
		}
	}
	cache := map[string]Item{}
	for j := range c.Decoders {
		d := &c.Decoders[j]
		if !d.Enabled || d.Command != "" {
			continue
		}
		if d.Input == nil {
			return fmt.Errorf("%s: automatic adapter requires input", d.ID)
		}
		name := Name(d.Mode)
		i, ok := cache[name]
		if !ok {
			var e error
			i, e = Find(Root(), c.Directory, d.Mode, "")
			if e != nil {
				return fmt.Errorf("%s: %w", d.ID, e)
			}
			cache[name] = i
		}
		d.Native = true
		d.Adapter = i.Source + " · unverified"
		if i.Verified {
			d.Adapter = i.Source + " · " + i.Version + " · " + i.Engine + " · SHA-256 verified"
		}
		d.Command = i.Path
		d.Args = []string{"--sample-rate", fmt.Sprint(d.Input.Rate), "--bandwidth", fmt.Sprint(d.Input.Width)}
		if d.Mode == "CW" && c.CWCopies > 0 {
			d.Args = append(d.Args, "--cw-copies", fmt.Sprint(c.CWCopies))
		}
		if name == "skimmaster-ft8" {
			d.Args = append(d.Args, "--mode", strings.ToLower(d.Mode))
		}
	}
	return nil
}

type limited []byte

func (b *limited) Write(p []byte) (int, error) {
	if len(*b)+len(p) > 4096 {
		return 0, errors.New("adapter response too large")
	}
	*b = append(*b, p...)
	return len(p), nil
}

type Metadata struct {
	Name, Version, Engine, Format, Rate, Arguments string
	Modes                                          []string
}

func metadata(i *Item, c *Metadata) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, i.Path, "--capabilities")
	cmd.Env = []string{}
	for _, key := range []string{"SystemRoot", "PATH", "TEMP", "TMP", "TMPDIR"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.WaitDelay = time.Second
	var raw limited
	cmd.Stdout = &raw
	if e := cmd.Run(); e != nil {
		return e
	}
	if json.Unmarshal(raw, c) != nil || strings.TrimSpace(c.Name) == "" || c.Version == "" || len(c.Modes) == 0 || !slices.Contains(strings.Split(c.Format, ","), "s16") {
		return errors.New("invalid decoder metadata")
	}
	return nil
}
func Probe(i *Item, mode string) error {
	var c Metadata
	if err := metadata(i, &c); err != nil {
		return err
	}
	if c.Name != Name(mode) || c.Version != "0.1.0" || c.Engine == "" || !slices.Contains(c.Modes, mode) || !slices.Contains(strings.Split(c.Format, ","), "s16") || mode != "CW" && c.Rate != "12000" || i.Verified && c.Engine != i.Engine {
		return fmt.Errorf("%s incompatible capabilities", i.Path)
	}
	i.Engine, i.Version = c.Engine, c.Version
	return nil
}
func Inventory(state string, probe bool) (map[string]Item, error) {
	out := map[string]Item{}
	var errs []error
	for _, m := range []string{"CW", "FT8", "FT4", "WSPR"} {
		i, e := Find(Root(), state, m, "")
		if e == nil && probe {
			e = Probe(&i, m)
		}
		if e != nil {
			if probe || !errors.Is(e, exec.ErrNotFound) {
				errs = append(errs, fmt.Errorf("%s: %w", m, e))
			}
			continue
		}
		out[m] = i
	}
	return out, errors.Join(errs...)
}
