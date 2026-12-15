package setup

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"skimmaster/internal/bundle"
	"strings"
	"testing"
)

func TestPicker(t *testing.T) {
	w := newWizard(t.TempDir())
	w.Auth = true
	c := bundle.Choice{Key: "@decoders/local/radio:FT4", Label: "FT4 · Radio", Mode: "FT4", Path: "radio"}
	w.Choices = []bundle.Choice{c}
	if !w.choose(c.Key) || w.choose("bogus") {
		t.Fatal("selection")
	}
	var b bytes.Buffer
	if err := w.tpl.Execute(&b, w); err != nil || !strings.Contains(b.String(), "FT4 · Radio") || strings.Contains(b.String(), "bin/ft8decoder") {
		t.Fatal(err, b.String())
	}
	cfg, err := w.build()
	if err != nil || cfg.Decoders[0].Command != "radio" || cfg.Decoders[0].Args[5] != "ft4" {
		t.Fatal(err, cfg.Decoders)
	}
}
func TestRecordingRate(t *testing.T) {
	f := NewForm()
	f.Dir = t.TempDir()
	f.Fields[2].Value = "wav"
	f.Fields[8].Value = "test.wav"
	b := make([]byte, 36)
	copy(b, "RF64")
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint32(b[24:], 96000)
	if e := os.WriteFile(filepath.Join(f.Dir, "test.wav"), b, 0600); e != nil {
		t.Fatal(e)
	}
	c, e := f.build()
	if e != nil || c.Receiver.Rate != 96000 {
		t.Fatal(c, e)
	}
}
