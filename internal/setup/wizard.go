package setup

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"skimmaster/internal/bundle"
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
	"skimmaster/internal/presets"
	"skimmaster/internal/receiver"
	"skimmaster/internal/schedule"
	"skimmaster/internal/webui"
	"strconv"
	"strings"
	"time"
)

var units = regexp.MustCompile(`(?i)^([0-9]+(?:\.[0-9]+)?)\s*([km]?)(?:hz|s/s)?$`)

func Hertz(s string) (uint32, error) {
	m := units.FindStringSubmatch(strings.TrimSpace(s))
	if m != nil && len(s) < 64 {
		n, _ := new(big.Rat).SetString(m[1])
		scale := map[string]int64{"": 1, "k": 1000, "m": 1000000}[strings.ToLower(m[2])]
		n.Mul(n, big.NewRat(scale, 1))
		if n.IsInt() && n.Sign() > 0 && n.Num().BitLen() <= 32 {
			return uint32(n.Num().Uint64()), nil
		}
	}
	return 0, fmt.Errorf("expected positive whole Hz: %q", s)
}

type Field struct{ Label, Value string }
type Form struct {
	Caps      capabilities
	Gain, AGC string
	Choices   []bundle.Choice
	Dir       string
	Fields    []Field
	Rows      [][]Field
	Message   string
}

func NewForm() Form {
	f := Form{Fields: []Field{
		{"Mode (managed/external)", "managed"}, {"Executable", "bin/easyspyserv.exe"}, {"Device", "tone"}, {"Data IP:port", "127.0.0.1:5555"}, {"Control (blank for fixed external)", "127.0.0.1:5556"}, {"Center", "14.1 MHz"}, {"Rate", "1 MS/s"}, {"Clients", "16"}, {"WAV recording", ""}, {"RTL upstream", ""}, {"ExtIO DLL", ""}, {"ExtIO host", ""}, {"Web IP:port", "127.0.0.1:8080"}, {"Basic auth (true/false)", "false"}, {"Daily UTC windows (name,Hz,start,end | ...)", ""},
	}}
	root := bundle.Root()
	if root != "" {
		if st, e := os.Stat(filepath.Join(root, bundle.Binary("easyspyserv"))); e == nil && st.Mode().IsRegular() {
			f.Fields[1].Value = "@bundle"
		}
		choices, warnings := bundle.Catalog(root)
		f.Choices = choices
		f.Message = strings.Join(warnings, "\n")
		defaults := map[string]string{}
		for _, c := range choices {
			if defaults[c.Mode] == "" || c.Default {
				defaults[c.Mode] = c.Key
			}
		}
		for _, p := range presets.HF() {
			if key := defaults[p.Mode]; key != "" {
				f.preset(p, key)
			}
		}
	}
	return f
}
func (f *Form) populate(root string) {
	available := map[string]bool{}
	for _, m := range []string{"CW", "FT8", "FT4", "WSPR"} {
		if _, err := os.Stat(filepath.Join(root, "decoders", bundle.Binary(bundle.Name(m)))); err != nil {
			continue
		}
		item, err := bundle.Find(root, "", m, "")
		if err != nil {
			f.Message += err.Error() + "\n"
			continue
		}
		available[m] = item.Source == "decoders"
	}
	for _, p := range presets.HF() {
		if !available[p.Mode] {
			continue
		}
		f.preset(p, "")
	}
}
func (f *Form) preset(p presets.Preset, key string) {
	f.add()
	row := f.Rows[len(f.Rows)-1]
	for j, x := range []string{"true", p.Band + " " + p.Mode, p.Mode, key, p.Input.Type, fmt.Sprint(p.Input.Frequency), p.Input.Side, fmt.Sprint(p.Input.Width), fmt.Sprint(p.Input.Rate), ""} {
		row[j].Value = x
	}
}
func (f *Form) choose(key string) bool {
	for _, c := range f.Choices {
		if c.Key == key {
			for _, p := range presets.HF() {
				if p.Mode == c.Mode && p.Band == "20m" {
					f.preset(p, key)
					return true
				}
			}
			f.add()
			row := f.Rows[len(f.Rows)-1]
			row[2].Value = c.Mode
			row[3].Value = key
			row[5].Value = "14.230 MHz"
			return true
		}
	}
	return false
}
func (f *Form) add() {
	f.Rows = append(f.Rows, []Field{{"Enabled", "true"}, {"Name", fmt.Sprintf("Decoder %d", len(f.Rows)+1)}, {"Mode", "FT8"}, {"Executable", "bin/ft8decoder.exe"}, {"Input", "AF"}, {"Frequency", "14.074 MHz"}, {"Sideband", "USB"}, {"Width", "3 kHz"}, {"Rate", "12 kS/s"}, {"Arguments (| separated)", ""}})
}
func (f *Form) build() (config.Config, error) {
	c := config.Default()
	r := config.DefaultReceiver()
	c.Receiver = &r
	c.Schema = 1
	a := f.Fields
	r.Mode = a[0].Value
	r.Command = a[1].Value
	r.Device = a[2].Value
	if r.Mode == "managed" && r.Device == "wav" && a[8].Value != "" {
		path := a[8].Value
		if !filepath.IsAbs(path) {
			path = filepath.Join(f.Dir, path)
		}
		rate, err := wavRate(path)
		if err != nil {
			return c, err
		}
		a = append([]Field(nil), a...)
		a[6].Value = fmt.Sprint(rate)
	}
	r.Address = a[3].Value
	r.Control = a[4].Value
	var e error
	if r.Frequency, e = Hertz(a[5].Value); e != nil {
		return c, e
	}
	if r.Rate, e = Hertz(a[6].Value); e != nil {
		return c, e
	}
	if r.Max, e = strconv.Atoi(a[7].Value); e != nil {
		return c, e
	}
	if r.Mode == "managed" {
		switch r.Device {
		case "wav":
			r.File = a[8].Value
			if r.File == "" {
				return c, fmt.Errorf("choose an IQ recording or enter its path")
			}
		case "rtl_tcp":
			r.Upstream = a[9].Value
			if r.Upstream == "" {
				r.Upstream = "127.0.0.1:1234"
			}
		case "extio":
			if r.Frequency > 2147483647 {
				return c, fmt.Errorf("classic ExtIO accepts centers up to 2147483647 Hz")
			}
			if len(f.Caps.Rates) > 0 && !hasOption(f.Caps.Rates, fmt.Sprint(r.Rate)) {
				return c, fmt.Errorf("choose an advertised ExtIO sample rate")
			}
			if f.Gain != "" && !hasOption(f.Caps.Gains, f.Gain) || f.AGC != "" && !hasOption(f.Caps.AGCs, f.AGC) {
				return c, fmt.Errorf("invalid ExtIO selection")
			}
			r.ExtGain = index(f.Gain)
			r.ExtAGC = index(f.AGC)
			r.DLL = a[10].Value
			r.Host = a[11].Value
			if r.DLL == "" || r.Host == "" {
				return c, fmt.Errorf("select an ExtIO DLL with a matching host installed")
			}
		}
	} else {
		r.Command = ""
		r.Device = ""
	}
	c.WebAddr = a[12].Value
	if c.WebAuth, e = strconv.ParseBool(a[13].Value); e != nil {
		return c, e
	}
	c.Address = r.Address
	c.Frequency = r.Frequency
	if r.Mode == "external" && r.Control != "" {
		if _, e = receiver.New(r.Control, os.Getenv("EASYSPYSERV_CONTROL_TOKEN")); e != nil {
			return c, e
		}
	}
	if a[14].Value != "" {
		for _, line := range strings.Split(a[14].Value, "|") {
			parts := strings.Split(line, ",")
			if len(parts) != 4 {
				return c, fmt.Errorf("schedule requires name,frequency,HH:MM,HH:MM")
			}
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			hz, err := Hertz(parts[1])
			if err != nil {
				return c, err
			}
			c.Profiles = append(c.Profiles, config.Profile{Name: parts[0], Frequency: &hz})
			c.Schedule = append(c.Schedule, schedule.Rule{Profile: parts[0], Start: parts[2], End: parts[3]})
		}
	}
	for j, row := range f.Rows {
		in := coverage.Input{Type: strings.ToUpper(row[4].Value), Side: strings.ToUpper(row[6].Value)}
		if in.Type == "IQ" {
			in.Side = ""
		}
		for k, v := range map[int]*uint32{5: &in.Frequency, 7: &in.Width, 8: &in.Rate} {
			if *v, e = Hertz(row[k].Value); e != nil {
				return c, e
			}
		}
		enabled, err := strconv.ParseBool(row[0].Value)
		if err != nil {
			return c, err
		}
		d := config.Decoder{ID: fmt.Sprintf("decoder-%d", j+1), Name: row[1].Value, Mode: strings.ToUpper(row[2].Value), Enabled: enabled, Command: row[3].Value, Input: &in, QueueCapacity: 16}
		d.WriteTimeout.Duration = 10 * time.Second
		if row[9].Value != "" {
			d.Args = strings.Split(row[9].Value, "|")
		}
		if strings.HasPrefix(d.Command, "@decoders/") {
			found := false
			for _, choice := range f.Choices {
				if choice.Key == d.Command {
					found = true
					if choice.Mode != d.Mode {
						return c, fmt.Errorf("%s: choose a %s decoder", d.Name, d.Mode)
					}
					if choice.Default {
						d.Command = ""
					} else {
						d.Command = choice.Path
						d.Args = choice.Args(in.Rate, in.Width)
					}
					break
				}
			}
			if !found {
				return c, fmt.Errorf("%s: decoder unavailable", d.Name)
			}
		}
		c.Decoders = append(c.Decoders, d)
	}
	if c.WebAddr != "" {
		if _, e = webui.New(c); e != nil {
			return c, e
		}
	}
	return c, c.Validate()
}
func preview(c config.Config) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s · %d Hz / %d S/s · %s", c.Receiver.Mode, c.Address, c.Frequency, c.Receiver.Rate, c.WebAddr)
	keys := map[coverage.Input]bool{}
	for _, d := range c.Decoders {
		state := d.Input.Match(c.Frequency, c.Receiver.Rate)
		if !d.Enabled {
			state = "disabled"
		}
		if state == "in range" {
			keys[*d.Input] = true
		}
		fmt.Fprintf(&b, "\n%s %s · %s", d.Name, d.Input, state)
	}
	fmt.Fprintf(&b, "\n%d channels including FFT", len(keys)+1)
	return b.String()
}
func CLI(dir string, in io.Reader, out io.Writer) error {
	f := NewForm()
	f.Dir = dir
	if f.Message != "" {
		fmt.Fprintln(out, f.Message)
	}
	scan := bufio.NewScanner(in)
	ask := func(fields []Field) error {
		for i, x := range fields {
			fmt.Fprintf(out, "%s [%s] (- clears): ", x.Label, x.Value)
			if !scan.Scan() {
				return io.EOF
			}
			v := strings.TrimSpace(scan.Text())
			if v == "-" {
				fields[i].Value = ""
			} else if v != "" {
				fields[i].Value = v
			}
		}
		return nil
	}
	for {
		if len(f.Choices) == 0 {
			if e := ask(f.Fields); e != nil {
				return e
			}
		} else {
			fmt.Fprint(out, "Receiver [tone / wav / rtl / rtl_tcp / hackrf / extio / external / advanced]: ")
			if !scan.Scan() {
				return io.EOF
			}
			source := scan.Text()
			if source != "external" && f.Fields[0].Value == "external" {
				f.Fields[0].Value = "managed"
				f.Fields[3].Value = "127.0.0.1:5555"
				f.Fields[4].Value = "127.0.0.1:5556"
			}
			switch source {
			case "external":
				f.Fields[0].Value = "external"
				f.Fields[4].Value = ""
				if e := ask(f.Fields[3:7]); e != nil {
					return e
				}
			case "rtl", "rtl_tcp", "hackrf", "extio":
				f.Fields[2].Value = source
				if source == "rtl_tcp" {
					if e := ask(f.Fields[9:10]); e != nil {
						return e
					}
				}
				if source == "extio" {
					plugins := discover(bundle.Root())
					for j, p := range plugins {
						fmt.Fprintf(out, "%d. %s (%d-bit)\n", j+1, p.Name, p.Bits)
					}
					if len(plugins) == 0 {
						fmt.Fprintln(out, "Install trusted plugins in", filepath.Join(bundle.Root(), "extio"))
						continue
					}
					fmt.Fprint(out, "Plugin number: ")
					if !scan.Scan() {
						return io.EOF
					}
					n, _ := strconv.Atoi(scan.Text())
					if n < 1 || n > len(plugins) {
						continue
					}
					f.selectPlugin(plugins[n-1].Name)
					f.probePlugin(context.Background())
					if f.Caps.Warning != "" {
						fmt.Fprintln(out, f.Caps.Warning)
					}
					for _, option := range []struct {
						title string
						list  []Field
						value *string
					}{{"Sample rate", f.Caps.Rates, &f.Fields[6].Value}, {"AGC", f.Caps.AGCs, &f.AGC}, {"Gain", f.Caps.Gains, &f.Gain}} {
						if len(option.list) == 0 {
							continue
						}
						for k, v := range option.list {
							fmt.Fprintf(out, "%d. %s\n", k+1, v.Label)
						}
						fmt.Fprintf(out, "%s number (Enter keeps default): ", option.title)
						if !scan.Scan() {
							return io.EOF
						}
						if scan.Text() != "" {
							k, _ := strconv.Atoi(scan.Text())
							if k < 1 || k > len(option.list) {
								return fmt.Errorf("invalid %s selection", option.title)
							}
							*option.value = option.list[k-1].Value
						}
					}
					if len(f.Caps.Rates) > 0 {
						if e := ask(f.Fields[5:6]); e != nil {
							return e
						}
						break
					}
				}
				if e := ask(f.Fields[5:7]); e != nil {
					return e
				}
			case "advanced":
				if e := ask(f.Fields); e != nil {
					return e
				}
			case "wav":
				f.Fields[2].Value = "wav"
				if e := ask(f.Fields[8:9]); e != nil {
					return e
				}
				if e := ask(f.Fields[5:6]); e != nil {
					return e
				}
			case "", "tone":
				f.Fields[2].Value = "tone"
			default:
				continue
			}
		}
		if len(f.Rows) > 0 {
			fmt.Fprintf(out, "%d decoder presets. Edit individually or remove all? [edit/clear/Enter to keep] ", len(f.Rows))
			if !scan.Scan() {
				return io.EOF
			}
			switch scan.Text() {
			case "clear":
				f.Rows = nil
			case "edit":
				for _, row := range f.Rows {
					if strings.HasPrefix(row[3].Value, "@decoders/") {
						fmt.Fprintln(out, row[1].Value)
						if e := ask(row[:2]); e != nil {
							return e
						}
						if e := ask(row[5:9]); e != nil {
							return e
						}
						continue
					}
					if e := ask(row); e != nil {
						return e
					}
				}
			}
		}
		for len(f.Rows) < 128 {
			fmt.Fprint(out, "Add decoder? [y/N] ")
			if !scan.Scan() {
				return io.EOF
			}
			if !strings.EqualFold(scan.Text(), "y") {
				break
			}
			if len(f.Choices) > 0 {
				for j, c := range f.Choices {
					fmt.Fprintf(out, "%d. %s\n", j+1, c.Label)
				}
				fmt.Fprint(out, "Choose decoder number: ")
				if !scan.Scan() {
					return io.EOF
				}
				j, _ := strconv.Atoi(scan.Text())
				if j < 1 || j > len(f.Choices) {
					continue
				}
				f.choose(f.Choices[j-1].Key)
				row := f.Rows[len(f.Rows)-1]
				if e := ask(row[1:2]); e != nil {
					return e
				}
				if e := ask(row[5:9]); e != nil {
					return e
				}
				continue
			}
			f.add()
			if e := ask(f.Rows[len(f.Rows)-1]); e != nil {
				return e
			}
		}
		c, e := f.build()
		if e != nil {
			fmt.Fprintln(out, e)
			continue
		}
		fmt.Fprintln(out, preview(c), "\nType SAVE to install and replace any existing config:")
		if !scan.Scan() || scan.Text() != "SAVE" {
			return fmt.Errorf("setup cancelled")
		}
		return Save(dir, c)
	}
}
