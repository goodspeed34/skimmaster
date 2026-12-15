package bundle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
	"strings"
	"testing"
)

func TestSearch(t *testing.T) {
	root, state, bin := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	n := Binary("skimmaster-ft8")
	var p string
	for _, dir := range []string{bin, filepath.Join(state, "bin"), filepath.Join(root, "decoders")} {
		if e := os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		p = filepath.Join(dir, n)
		if e := os.WriteFile(p, []byte("fixture"), 0700); e != nil {
			t.Fatal(e)
		}
		for _, m := range []string{"FT4", "FT8"} {
			i, e := Find(root, state, m, "")
			if e != nil || i.Path != p || i.Verified {
				t.Fatal(i, e)
			}
		}
	}
	digest, _ := Digest(p)
	b, _ := json.Marshal(map[string]Item{n: {SHA256: digest, Engine: "test", Version: "0.1.0"}})
	if e := os.WriteFile(filepath.Join(filepath.Dir(p), "decoders.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	if i, e := Find(root, state, "FT8", ""); e != nil || !i.Verified {
		t.Fatal(i, e)
	}
	if e := os.WriteFile(p, []byte("changed"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := Find(root, state, "FT8", ""); e == nil {
		t.Fatal("ignored checksum")
	}
	if i, e := Find(root, state, "FT8", filepath.Join(bin, n)); e != nil || i.Source != "explicit" {
		t.Fatal(i, e)
	}
	c := config.Config{Directory: state, Decoders: []config.Decoder{{Mode: "FT4", Enabled: true, Input: &coverage.Input{Rate: 12000, Width: 3000}}, {Mode: "FT8", Enabled: true, Command: "custom", Args: []string{"-own"}}}}
	if e := Configure(&c); e != nil || strings.Join(c.Decoders[0].Args, " ") != "--sample-rate 12000 --bandwidth 3000 --mode ft4" || c.Decoders[1].Args[0] != "-own" {
		t.Fatal(c, e)
	}
}
