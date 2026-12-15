package setup

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestCapabilities(t *testing.T) {
	for _, s := range []string{"", "EXTIO1\nrate 0 -1\nEND", "EXTIO1\nrate 0 960000", "EXTIO1\nagc 16 none\nEND"} {
		if _, e := parseCapabilities(s); e == nil {
			t.Fatal(s)
		}
	}
	w := newWizard(t.TempDir())
	w.Auth = true
	w.Switch("extio")
	w.Fields[10].Value = "test.dll"
	w.Fields[11].Value = "host.exe"
	w.Fields[6].Value = "960000"
	c, e := parseCapabilities("EXTIO1\nrate 0 960000\ngain 0 5 dB\nagc 1 Tuner\nEND")
	if e != nil {
		t.Fatal(e)
	}
	w.Caps = c
	w.Gain = "0"
	w.AGC = "1"
	cfg, e := w.build()
	if e != nil || *cfg.Receiver.ExtGain != 0 || *cfg.Receiver.ExtAGC != 1 {
		t.Fatal(e)
	}
	var b bytes.Buffer
	if e = w.tpl.Execute(&b, w); e != nil || !strings.Contains(b.String(), "960000 S/s") || !strings.Contains(b.String(), "Tuner") {
		t.Fatal(e)
	}
	w.Fields[6].Value = "500000"
	if _, e = w.build(); e == nil {
		t.Fatal("unsupported rate")
	}
}
func TestRTLMetadata(t *testing.T) {
	root := os.Getenv("SKIM_RTL_FIXTURE")
	if root == "" {
		t.Skip("optional RTL DLL")
	}
	for _, p := range discover(root) {
		if p.Name == "ExtIO_RTL.dll" {
			c, e := inspectPlugin(t.Context(), p.Host, p.Path)
			if e != nil || len(c.Rates) != 9 || len(c.AGCs) != 4 || !hasOption(c.Rates, "2400000") {
				t.Fatal(c, e)
			}
			return
		}
	}
	t.Fatal("missing fixture")
}
func TestSlowGain(t *testing.T) {
	c, e := partial("EXTIO1\r\nrate 0 250000\r\nagc 0 None\r\nGAIN\r\ngain 0 incomplete")
	if e != nil || len(c.Gains) != 0 || len(c.Rates) != 1 || len(c.AGCs) != 1 || c.Warning == "" {
		t.Fatal(c, e)
	}
}
