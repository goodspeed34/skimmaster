package setup

import (
	"context"
	"debug/pe"
	"fmt"
	"os"
	"path/filepath"
	"skimmaster/internal/bundle"
	"skimmaster/internal/receiver"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/spyproc"
	"sort"
	"strings"
	"time"
)

type plugin struct {
	Name, Path, Host string
	Bits             int
}

func discover(root string) []plugin {
	if root == "" {
		return nil
	}
	dir := filepath.Join(root, "extio")
	f, e := os.Open(dir)
	if e != nil {
		return nil
	}
	defer f.Close()
	list, _ := f.ReadDir(256)
	var out []plugin
	for _, v := range list {
		if !v.Type().IsRegular() || !strings.EqualFold(filepath.Ext(v.Name()), ".dll") {
			continue
		}
		path := filepath.Join(dir, v.Name())
		file, e := pe.Open(path)
		if e != nil {
			continue
		}
		file.Close()
		if file.Characteristics&pe.IMAGE_FILE_DLL == 0 {
			continue
		}
		bits := 0
		switch file.Machine {
		case pe.IMAGE_FILE_MACHINE_I386:
			bits = 32
		case pe.IMAGE_FILE_MACHINE_AMD64:
			bits = 64
		default:
			continue
		}
		host := filepath.Join(dir, fmt.Sprintf("easyspyserv-extio%d.exe", bits))
		if st, e := os.Stat(host); e != nil || !st.Mode().IsRegular() {
			host = ""
		}
		out = append(out, plugin{v.Name(), path, host, bits})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
func (f *Form) selectPlugin(name string) {
	f.Fields[10].Value = ""
	f.Fields[11].Value = ""
	for _, p := range discover(bundle.Root()) {
		if p.Name == name {
			f.Fields[10].Value = p.Path
			f.Fields[11].Value = p.Host
			break
		}
	}
}
func (f Form) test(ctx context.Context) string {
	f.Rows = nil
	f.Fields = append([]Field(nil), f.Fields...)
	f.Fields[14].Value = ""
	c, e := f.build()
	if e != nil {
		return "Test failed · " + e.Error()
	}
	if err := checkRadio(*c.Receiver); err != nil {
		return "Test failed · " + err.Error()
	}
	Resolve(f.Dir, &c)
	if e = bundle.Configure(&c); e != nil {
		return "Test failed · " + e.Error()
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var center, rate uint32
	check := func() error { var err error; center, rate, err = spyclient.Probe(ctx, c); return err }
	r := c.Receiver
	if r.Mode == "managed" {
		e = spyproc.Test(ctx, *r, func() error {
			if err := frame(ctx, c); err != nil {
				return err
			}
			center, rate = r.Frequency, r.Rate
			return nil
		})
	} else {
		if r.Control != "" {
			api, err := receiver.New(r.Control, os.Getenv("EASYSPYSERV_CONTROL_TOKEN"))
			if err != nil {
				return err.Error()
			}
			_, e = api.Request(ctx, 0, 0)
		}
		if e == nil {
			e = check()
		}
	}
	if e != nil {
		hint := ""
		if strings.Contains(e.Error(), "bind:") {
			hint = "\nCheck Advanced settings for a listener port already in use."
		} else if r.Mode == "managed" {
			switch r.Device {
			case "rtl_tcp":
				hint = "\nCheck that rtl_tcp is running at " + r.Upstream + " and has a free client slot."
			case "rtl":
				hint = "\nCheck USB access and close other programs using the dongle. Try rtl_test."
			case "hackrf":
				hint = "\nCheck USB access and close other programs using the radio. Try hackrf_info."
			}
		}
		return "Test failed · " + e.Error() + hint
	}
	if r.Mode == "managed" {
		return fmt.Sprintf("Connected · %d Hz center · %d S/s · Spectrum received · Settings unchanged", center, rate)
	}
	return fmt.Sprintf("Connected · %d Hz center · %d Hz usable bandwidth · Settings unchanged", center, rate)
}

type source struct{ ID, Label string }

func (w *wizard) Sources() []source {
	return []source{{"tone", "Test tone"}, {"wav", "IQ recording"}, {"rtl", "RTL-SDR"}, {"rtl_tcp", "RTL over TCP"}, {"hackrf", "HackRF"}, {"extio", "ExtIO"}, {"external", "Existing EasySpyServ"}}
}
func (w *wizard) Source() string {
	if w.Fields[0].Value == "external" {
		return "external"
	}
	return w.Fields[2].Value
}
func (w *wizard) Plugins() []plugin { return discover(bundle.Root()) }
func (w *wizard) Folder() string    { return filepath.Join(bundle.Root(), "extio") }
func (w *wizard) Switch(id string) {
	for _, s := range w.Sources() {
		if id != s.ID {
			continue
		}
		if id == w.Source() {
			return
		}
		if id == "external" {
			w.managed = [2]string{w.Fields[3].Value, w.Fields[4].Value}
			if w.external[0] == "" {
				w.external[0] = "127.0.0.1:5555"
			}
			w.Fields[0].Value = "external"
			w.Fields[3].Value, w.Fields[4].Value = w.external[0], w.external[1]
		} else {
			if w.Source() == "external" {
				w.external = [2]string{w.Fields[3].Value, w.Fields[4].Value}
				w.Fields[3].Value, w.Fields[4].Value = w.managed[0], w.managed[1]
			}
			w.Fields[0].Value = "managed"
			if w.Fields[5].Value == "14.1 MHz" && (id == "rtl" || id == "rtl_tcp" || id == "extio") {
				w.Fields[5].Value = "100 MHz"
			}
			if w.Fields[6].Value == "1 MS/s" || w.Fields[6].Value == "8 MS/s" || w.Fields[6].Value == "2.4 MS/s" {
				switch id {
				case "rtl", "rtl_tcp", "extio":
					w.Fields[6].Value = "2.4 MS/s"
				case "hackrf":
					w.Fields[6].Value = "8 MS/s"
				default:
					w.Fields[6].Value = "1 MS/s"
				}
			}
			w.Fields[2].Value = id
		}
		return
	}
}
