package setup

import (
	"bufio"
	"fmt"
	"io"
	"math/big"
	"os"
	"regexp"
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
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
	Fields  []Field
	Rows    [][]Field
	Message string
}

func NewForm() Form {
	return Form{Fields: []Field{
		{"Mode (managed/external)", "managed"}, {"Executable", "bin/easyspyserv.exe"}, {"Device", "tone"}, {"Data IP:port", "127.0.0.1:5555"}, {"Control (blank for fixed external)", "127.0.0.1:5556"}, {"Center", "14.1 MHz"}, {"Rate", "1 MS/s"}, {"Clients", "16"}, {"WAV recording", ""}, {"RTL upstream", ""}, {"ExtIO DLL", ""}, {"ExtIO host", ""}, {"Web IP:port", "127.0.0.1:8080"}, {"Basic auth (true/false)", "false"}, {"Daily UTC windows (name,Hz,start,end | ...)", ""},
	}}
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
	r.File = a[8].Value
	r.Upstream = a[9].Value
	r.DLL = a[10].Value
	r.Host = a[11].Value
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
		if e := ask(f.Fields); e != nil {
			return e
		}
		for _, row := range f.Rows {
			if e := ask(row); e != nil {
				return e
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
