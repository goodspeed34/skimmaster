package bundle

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type Choice struct {
	Key, Label, Mode, Path, Arguments string
	Default                           bool
}

// Catalog probes only the trusted installation directory and its local additions.
// Never execute arbitrary PATH entries while rendering setup.
func Catalog(root string) ([]Choice, []string) {
	var out []Choice
	var warnings []string
	if root == "" {
		return nil, nil
	}
	deadline := time.Now().Add(12 * time.Second)
	for _, sub := range []string{"decoders", "decoders/local"} {
		dir := filepath.Join(root, sub)
		f, e := os.Open(dir)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			warnings = append(warnings, e.Error())
			continue
		}
		entries, _ := f.ReadDir(65)
		f.Close()
		if len(entries) > 64 {
			warnings = append(warnings, "Too many files in "+sub+" (limit 64)")
			continue
		}
		for _, entry := range entries {
			n := entry.Name()
			if !entry.Type().IsRegular() || strings.HasPrefix(n, ".") || runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(n), ".exe") {
				continue
			}
			info, e := entry.Info()
			if e != nil || runtime.GOOS != "windows" && info.Mode()&0111 == 0 {
				continue
			}
			if time.Now().After(deadline) {
				return out, append(warnings, "Decoder discovery timed out")
			}
			i, e := inspect(filepath.Join(dir, n), sub)
			var c Metadata
			if e == nil {
				e = metadata(&i, &c)
			}
			if e != nil || i.Verified && (c.Version != i.Version || c.Engine != i.Engine) {
				warnings = append(warnings, n+" failed decoder checks")
				continue
			}
			seen := map[string]bool{}
			for _, m := range c.Modes {
				if seen[m] || Name(m) == "" && m != "SSTV" {
					continue
				}
				seen[m] = true
				def := sub == "decoders" && Name(m) != "" && Binary(Name(m)) == n
				if def && (c.Name != Name(m) || c.Version != "0.1.0" || m != "CW" && c.Rate != "12000") {
					warnings = append(warnings, n+" incompatible with "+m)
					continue
				}
				if c.Rate != "" && c.Rate != "configured" && c.Rate != "12000" || m == "CW" && c.Rate == "12000" {
					continue
				}
				if c.Arguments != "" && c.Arguments != "none" && c.Arguments != "bridge" {
					continue
				}
				key := "@" + sub + "/" + n + ":" + m
				out = append(out, Choice{key, fmt.Sprintf("%s · %s %s (%s)", m, c.Name, c.Version, c.Engine), m, i.Path, c.Arguments, def})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, warnings
}
func (c Choice) Args(rate, width uint32) []string {
	switch c.Arguments {
	case "none":
		return nil
	case "bridge":
		return []string{"--mode", c.Mode, "--iq-rate", fmt.Sprint(rate)}
	}
	a := []string{"--sample-rate", fmt.Sprint(rate), "--bandwidth", fmt.Sprint(width)}
	if c.Mode == "FT4" || c.Mode == "FT8" {
		a = append(a, "--mode", strings.ToLower(c.Mode))
	}
	return a
}
