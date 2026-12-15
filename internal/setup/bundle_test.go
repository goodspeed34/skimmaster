package setup

import (
	"os"
	"path/filepath"
	"skimmaster/internal/bundle"
	"testing"
)

func TestBundledForm(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "decoders")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	for _, m := range []string{"CW", "FT8", "WSPR"} {
		if e := os.WriteFile(filepath.Join(dir, bundle.Binary(bundle.Name(m))), []byte("fixture"), 0700); e != nil {
			t.Fatal(e)
		}
	}
	f := NewForm()
	f.Rows = nil
	f.populate(root)
	c, e := f.build()
	if e != nil || len(c.Decoders) != 38 {
		t.Fatal(e, len(c.Decoders))
	}
	for _, d := range c.Decoders {
		if d.Command != "" || len(d.Args) != 0 {
			t.Fatal(d)
		}
	}
}
