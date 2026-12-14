package worker

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"skimmaster/internal/router"
)

func TestSupervision(t *testing.T) {
	name := "mockdecoder"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe := filepath.Join(t.TempDir(), name)
	if out, e := exec.Command("go", "build", "-o", exe, "../../testdata/mockdecoder").CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, out)
	}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"exit", []string{"-exit-after=1", "-exit-code=2"}},
		{"timeout", []string{"-stall-after=0"}},
		{"shutdown", []string{"-stall-after=0"}},
		{"parse", []string{"-malformed-every=1", "-trailing-every=1", "-oversize-every=1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			w := fixture(&buf)
			w.cfg.Command = exe
			w.cfg.Args = append(tc.args, "-chunk=1")
			if tc.name == "shutdown" {
				w.cfg.WriteTimeout.Duration = time.Hour
			}
			stop := start(t, w)
			until(t, func() bool { return w.Stats().Starts > 0 })
			first := w.Stats().SessionID
			src := router.Source{Generation: 1}
			switch tc.name {
			case "exit":
				until(t, func() bool { return w.Stats().Restarts == 1 })
			case "timeout", "shutdown":
				time.Sleep(150 * time.Millisecond)
				if w.Stats().Timeouts != 0 {
					t.Fatal("idle watchdog")
				}
				block := make([]byte, 1<<20)
				for range 10 {
					w.Offer(src, block)
				}
				if tc.name == "timeout" {
					until(t, func() bool { return w.Stats().Restarts == 1 })
					if w.Stats().Timeouts != 1 || w.Stats().Dropped == 0 {
						t.Fatal(w.Stats())
					}
				} else {
					time.Sleep(20 * time.Millisecond)
				}
			case "parse":
				until(t, func() bool { return w.Stats().Valid == 1 })
				if w.Stats().Oversized != 1 || w.Stats().Malformed != 2 {
					t.Fatal(w.Stats())
				}
			}
			if tc.name == "exit" || tc.name == "timeout" {
				st := w.Stats()
				if st.Generation != 1 || st.SessionID <= first {
					t.Fatal(st)
				}
			}
			stop()
			if !strings.Contains(buf.String(), "stderr=") {
				t.Fatal(buf.String())
			}
		})
	}
}
