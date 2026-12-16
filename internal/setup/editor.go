package setup

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"skimmaster/internal/bundle"
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
	"skimmaster/internal/presets"
	"skimmaster/internal/router"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed editor.html
var editorHTML string

func bands() []presets.Preset {
	var out []presets.Preset
	for _, p := range presets.HF() {
		if p.Mode == "CW" {
			out = append(out, p)
		}
	}
	return out
}
func mhz(hz uint32) string { return fmt.Sprintf("%d.%06d MHz", hz/1000000, hz%1000000) }

type tuning struct{ Band, Center, Span string }

func describe(hz uint32, window router.Window) tuning {
	return tuning{router.BandLabel(hz), strings.TrimSuffix(mhz(hz), " MHz"), window.MHzSpan()}
}
func listening(in coverage.Input) tuning {
	window := in.Window()
	if in.Type == "IQ" {
		window = router.Capture(in.Frequency, in.Width)
	}
	return describe(in.Frequency, window)
}
func (w *wizard) Listening(row []Field) tuning {
	hz, e := Hertz(row[5].Value)
	width, e2 := Hertz(row[7].Value)
	if e != nil || e2 != nil {
		return tuning{"—", "—", "Check units"}
	}
	return listening(coverage.Input{Frequency: hz, Width: width, Type: strings.ToUpper(row[4].Value), Side: strings.ToUpper(row[6].Value)})
}

type decoderEntry struct {
	Index   int
	Decoder config.Decoder
	tuning
}

func (d draft) Entries() []decoderEntry {
	c := d.Config
	out := make([]decoderEntry, 0, len(c.Decoders))
	for i, dec := range c.Decoders {
		if d.Ready && !dec.Enabled {
			continue
		}
		t := tuning{router.BandLabel(c.Frequency), strings.TrimSuffix(mhz(c.Frequency), " MHz"), "Shared receiver"}
		if dec.Input != nil {
			t = listening(*dec.Input)
		}
		out = append(out, decoderEntry{i, dec, t})
	}
	// Display order never changes the submitted field IDs or stored order.
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Decoder.Input, out[j].Decoder.Input
		if a == nil || b == nil {
			return a != nil
		}
		return a.Frequency < b.Frequency
	})
	return out
}
func (d draft) Capture() tuning {
	r := d.Config.Receiver
	return describe(r.Frequency, router.Capture(r.Frequency, r.Rate))
}

var editorPage = template.Must(template.New("editor").Funcs(template.FuncMap{"bands": bands, "mhz": mhz}).Parse(editorHTML))

type draft struct {
	Token, Message string
	Config         config.Config
	Ready          bool
	Band           string
	Radios         []source
}

func fileDigest(path string) ([32]byte, error) {
	data, err := os.ReadFile(path)
	return sha256.Sum256(data), err
}

// Editor only changes allowlisted tuning and decoder controls. Never round-trip
// command lines, credentials or device paths through the browser.
func Editor(path, dir string, changes chan config.Config, controls ...Scheduler) (http.Handler, error) {
	digest, err := fileDigest(path)
	if err != nil {
		return nil, err
	}
	var lock sync.Mutex
	var d draft
	reset := func() error {
		c, err := config.Load(path)
		d = draft{Token: rand.Text(), Config: c, Band: "20m"}
		if c.Receiver != nil && c.Receiver.Mode == "managed" {
			d.Radios = []source{{"tone", "Test tone"}, {"rtl", "RTL-SDR"}, {"hackrf", "HackRF"}}
			for _, p := range discover(bundle.Root()) {
				if p.Host != "" {
					d.Radios = append(d.Radios, source{"plugin-" + p.Name, "ExtIO · " + p.Name})
				}
			}
		}
		for _, p := range bands() {
			if p.Band == strings.ReplaceAll(router.BandLabel(c.Frequency), " ", "") {
				d.Band = p.Band
				break
			}
		}
		return err
	}
	if err = reset(); err != nil {
		return nil, err
	}
	var control Scheduler
	if len(controls) > 0 {
		control = controls[0]
	}
	weekly := newWeekly(d.Config)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.Host)
		peer, _, _ := net.SplitHostPort(r.RemoteAddr)
		if (!net.ParseIP(host).IsLoopback() && host != "localhost") || !net.ParseIP(peer).IsLoopback() {
			http.Error(w, "Local station only", 403)
			return
		}
		if r.Method == "POST" {
			r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
			if r.Header.Get("Origin") != "http://"+r.Host || r.ParseForm() != nil {
				http.Error(w, "Invalid submission", 403)
				return
			}
		} else if r.Method != "GET" {
			http.Error(w, "GET or POST required", 405)
			return
		}
		lock.Lock()
		defer lock.Unlock()
		scheduler := r.URL.Path == "/scheduler"
		if r.Method == "GET" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if scheduler {
				weekly.render(w, control)
				return
			}
			editorPage.Execute(w, d)
			return
		}
		token := d.Token
		if scheduler {
			token = weekly.Token
		}
		if !same(token, r.PostForm.Get("csrf")) {
			http.Error(w, "These settings are stale. Reload before editing.", 409)
			return
		}
		if now, e := fileDigest(path); e != nil || now != digest {
			http.Error(w, "The station file changed outside the console. Restart to load it.", 409)
			return
		}
		if scheduler {
			if len(changes) != 0 || len(control.Updates) != 0 {
				http.Error(w, "Waiting for previous settings to apply. Retry shortly.", 409)
				return
			}
			if weekly.submit(r.PostForm, control, path) {
				digest, _ = fileDigest(path)
				d.Config.SchedulePaused = weekly.saved.SchedulePaused
				d.Config.Profiles, d.Config.Schedule = weekly.saved.Profiles, weekly.saved.Schedule
				d.Config.MinDwell, d.Config.Cooldown = weekly.saved.MinDwell, weekly.saved.Cooldown
				d.Ready = false
				d.Token = rand.Text()
				d.Message = "Schedule changed. Review station settings before applying."
			}
			http.Redirect(w, r, "/scheduler", 303)
			return
		}
		d.Token = rand.Text()
		action := r.PostForm.Get("action")
		switch action {
		case "cancel":
			if reset() != nil {
				http.Error(w, "Cannot reload configuration", 500)
				return
			}
		case "back":
			d.Ready = false
			d.Message = ""
		case "review", "band", "add":
			d.Ready = false
			if e := d.update(r.PostForm, action); e != nil {
				d.Message = e.Error()
			} else {
				d.Message = coverageSummary(d.Config)
				d.Ready = action == "review"
				if rx := d.Config.Receiver; rx != nil && d.Ready {
					if err := checkRadio(*rx); err != nil {
						d.Ready = false
						d.Message = err.Error()
					}
				}
			}
		case "apply":
			if !d.Ready || len(changes) != 0 || len(control.Updates) != 0 {
				http.Error(w, "Review the settings first or wait for reception to restart.", 409)
				return
			}
			// Load a separate copy for runtime path resolution.
			runtime := d.Config
			runtime.Decoders = append([]config.Decoder(nil), runtime.Decoders...)
			if runtime.Receiver != nil {
				rx := *runtime.Receiver
				runtime.Receiver = &rx
			}
			if dir != "" {
				Resolve(dir, &runtime)
			}
			if e := bundle.Configure(&runtime); e != nil {
				d.Message = "Decoder or receiver unavailable. Check the installed programs and selected modes."
				d.Ready = false
				break
			}
			if e := save(filepath.Dir(path), filepath.Base(path), d.Config); e != nil {
				d.Message = "Cannot save settings. Check folder permissions."
				break
			}
			digest, _ = fileDigest(path)
			changes <- runtime
			weekly.setStation(d.Config)
			weekly.Token = rand.Text()
			weekly.Ready = false
			weekly.Message = "Station changed. Review your schedule before applying."
			d.Ready = false
			d.Message = "Saved. Reception is restarting. Check Overview for live signals."
		default:
			http.Error(w, "Unknown action", 400)
			return
		}
		http.Redirect(w, r, "/settings", 303)
	}), nil
}

func (d *draft) update(v url.Values, action string) error {
	c := &d.Config
	hz, err := Hertz(v.Get("center"))
	if err != nil {
		return fmt.Errorf("Enter a center frequency with units, for example 14.1 MHz")
	}
	for _, p := range bands() {
		if p.Band == v.Get("band") {
			d.Band = p.Band
			if action == "band" {
				hz = p.Input.Frequency
			}
		}
	}
	c.Frequency = hz
	if rx := c.Receiver; rx != nil {
		rx.Frequency = hz
		if rx.Device != "wav" {
			rate, e := Hertz(v.Get("rate"))
			if e != nil {
				return fmt.Errorf("Enter the receiver rate, for example 1 MS/s")
			}
			rx.Rate = rate
		}
		if radio := v.Get("radio"); radio != "" && rx.Mode == "managed" {
			next := *rx
			next.File, next.DLL, next.Host, next.Upstream = "", "", "", ""
			next.ExtGain, next.ExtAGC = nil, nil
			switch radio {
			case "tone", "rtl", "hackrf":
				next.Device = radio
			default:
				for _, p := range discover(bundle.Root()) {
					if radio == "plugin-"+p.Name && p.Host != "" {
						next.Device = "extio"
						next.DLL, next.Host = p.Path, p.Host
						break
					}
				}
				if next.DLL == "" {
					return fmt.Errorf("Choose an installed radio")
				}
			}
			if rx.Device == "wav" {
				next.Rate = 1000000
			}
			*rx = next
		}
	} else {
		c.Sideband = v.Get("side")
	}
	copies, err := strconv.Atoi(v.Get("copies"))
	if err != nil || copies < 1 || copies > 3 {
		return fmt.Errorf("Choose a CW confirmation level")
	}
	c.CWCopies = copies
	for i := range c.Decoders {
		dec := &c.Decoders[i]
		key := strconv.Itoa(i)
		dec.Enabled = v.Has("use" + key)
		if dec.Input == nil {
			continue
		}
		in := *dec.Input
		for _, field := range []struct {
			name string
			dst  *uint32
		}{{"frequency", &in.Frequency}, {"width", &in.Width}, {"rate", &in.Rate}} {
			val, e := Hertz(v.Get(field.name + key))
			if e != nil {
				return fmt.Errorf("%s: check %s and units", dec.ID, field.name)
			}
			*field.dst = val
		}
		if in.Type == "AF" {
			in.Side = v.Get("side" + key)
		}
		dec.Input = &in
	}
	if action == "add" && c.Receiver != nil {
		if len(c.Decoders) >= 128 {
			return fmt.Errorf("Decoder limit reached")
		}
		found := false
		for _, p := range presets.HF() {
			if p.Band != v.Get("band") || p.Mode != v.Get("mode") {
				continue
			}
			found = true
			for i := range c.Decoders {
				x := &c.Decoders[i]
				if x.Mode == p.Mode && *x.Input == p.Input {
					x.Enabled = true
					return c.Validate()
				}
			}
			id := p.Band + "-" + strings.ToLower(p.Mode)
			c.Decoders = append(c.Decoders, config.Decoder{ID: fmt.Sprintf("%s-%d", id, len(c.Decoders)+1), Name: p.Band + " " + p.Mode, Mode: p.Mode, Enabled: true, Input: &p.Input, QueueCapacity: 16, WriteTimeout: config.Duration{Duration: 10 * time.Second}})
			break
		}
		if !found {
			return fmt.Errorf("No standard preset for this mode on that band")
		}
	}
	return c.Validate()
}

func coverageSummary(c config.Config) string {
	enabled := 0
	for _, dec := range c.Decoders {
		if dec.Enabled {
			enabled++
		}
	}
	if enabled == 0 {
		return "No decoders enabled. Select a preset to receive callsigns or messages."
	}
	msg := fmt.Sprintf("Decoder presets: %d ready to save · %s · %s base center", enabled, router.BandLabel(c.Frequency), mhz(c.Frequency))
	if c.Receiver != nil {
		msg += " · " + router.Capture(c.Frequency, c.Receiver.Rate).MHzSpan() + " MHz capture"
	}
	return msg
}
