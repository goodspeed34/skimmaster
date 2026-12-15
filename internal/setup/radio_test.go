package setup

import (
	"net"
	"os"
	"path/filepath"
	"skimmaster/internal/config"
	"strings"
	"testing"
)

func TestRadioErrors(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, v := range []struct{ dev, tool string }{{"rtl", "rtl_sdr"}, {"hackrf", "hackrf_transfer"}, {"rtl_tcp", "host:port"}} {
		r := config.DefaultReceiver()
		r.Device = v.dev
		e := checkRadio(r)
		if e == nil || !strings.Contains(e.Error(), v.tool) || !strings.Contains(e.Error(), map[bool]string{true: "Rate", false: "Center"}[v.dev == "hackrf"]) {
			t.Fatal(e)
		}
	}
}
func TestReceiverTCPRefused(t *testing.T) {
	root := os.Getenv("SKIM_RECEIVER_FIXTURE")
	if root == "" {
		t.Skip("optional receiver fixture")
	}
	w := newWizard(t.TempDir())
	w.Switch("rtl_tcp")
	w.Fields[1].Value = filepath.Join(root, "easyspyserv.exe")
	var ports []net.Listener
	for _, i := range []int{3, 4, 9} {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		w.Fields[i].Value = l.Addr().String()
		ports = append(ports, l)
	}
	// Reserve three distinct ports, then simulate an offline upstream.
	for _, p := range ports {
		p.Close()
	}
	result := w.Form.test(t.Context())
	if !strings.Contains(result, w.Fields[9].Value) || !strings.Contains(result, "connection failed") {
		t.Fatal(result)
	}
	t.Log(result)
}
