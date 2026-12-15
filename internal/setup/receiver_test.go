package setup

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReceiverFields(t *testing.T) {
	w := newWizard(t.TempDir())
	w.Auth = true
	for _, id := range []string{"external", "wav", "rtl_tcp", "extio", "tone", "hackrf", "rtl"} {
		w.Switch(id)
		var b bytes.Buffer
		if err := w.tpl.Execute(&b, w); err != nil {
			t.Fatal(err)
		}
		for field, want := range map[string]bool{"plugin": id == "extio", "v0_8": id == "wav", "v0_9": id == "rtl_tcp", "v0_6": id != "wav", "v0_1": id != "external"} {
			if strings.Contains(b.String(), "name=\""+field+"\"") != want {
				t.Errorf("%s field %s", id, field)
			}
		}
	}
}
func TestReceiverSmoke(t *testing.T) {
	root := os.Getenv("SKIM_RECEIVER_FIXTURE")
	if root == "" {
		t.Skip("optional receiver fixture")
	}
	w := newWizard(t.TempDir())
	w.Fields[1].Value = filepath.Join(root, "easyspyserv.exe")
	for _, j := range []int{3, 4} {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		w.Fields[j].Value = l.Addr().String()
		l.Close()
	}
	for _, dev := range []string{"tone", "extio"} {
		w.Switch(dev)
		if dev == "extio" {
			list := discover(root)
			if len(list) != 1 || list[0].Bits != 64 || list[0].Host == "" {
				t.Fatal(list)
			}
			w.Fields[10].Value = list[0].Path
			w.Fields[11].Value = list[0].Host
			w.Fields[6].Value = "2400000"
		}
		result := w.Form.test(t.Context())
		t.Log(dev, result)
		if !strings.HasPrefix(result, "Connected") {
			t.Fatal(result)
		}
		for _, j := range []int{3, 4} {
			l, e := net.Listen("tcp", w.Fields[j].Value)
			if e != nil {
				t.Fatal(e)
			}
			l.Close()
		}
	}
}
