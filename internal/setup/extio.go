package setup

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"skimmaster/internal/process"
	"strconv"
	"strings"
	"time"
)

type capabilities struct {
	Rates, Gains, AGCs []Field
	Warning            string
}
type boundedOutput []byte

func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(*b)+len(p) > 32768 {
		return 0, fmt.Errorf("plugin response too large")
	}
	*b = append(*b, p...)
	return len(p), nil
}
func inspectPlugin(ctx context.Context, host, path string) (capabilities, error) {
	cmd := exec.Command(host, "--capabilities", path)
	cmd.Env = []string{}
	for _, k := range []string{"SystemRoot", "PATH", "TEMP", "TMP"} {
		cmd.Env = append(cmd.Env, k+"="+os.Getenv(k))
	}
	var data, diag boundedOutput
	cmd.Stdout = &data
	cmd.Stderr = &diag
	cmd.WaitDelay = time.Second
	g, e := process.Start(cmd)
	if e != nil {
		return capabilities{}, e
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e = <-done:
		g.Kill()
	case <-ctx.Done():
		g.Kill()
		<-done
		return capabilities{}, ctx.Err()
	case <-time.After(3 * time.Second):
		g.Kill()
		<-done
		return partial(string(data))
	}
	if e != nil {
		return capabilities{}, fmt.Errorf("%v %.256s", e, diag)
	}
	return parseCapabilities(strings.ReplaceAll(string(data), "\r", ""))
}
func parseCapabilities(s string) (capabilities, error) {
	var c capabilities
	lines := strings.Split(strings.TrimSpace(s), "\n")
	bad := fmt.Errorf("invalid ExtIO response")
	if len(lines) < 2 || lines[0] != "EXTIO1" || lines[len(lines)-1] != "END" {
		return c, bad
	}
	for _, line := range lines[1 : len(lines)-1] {
		if line == "AGC" || line == "GAIN" {
			continue
		}
		parts := strings.SplitN(line, " ", 3)
		if len(parts) != 3 {
			return c, bad
		}
		j, e := strconv.Atoi(parts[1])
		if e != nil || j < 0 {
			return c, bad
		}
		opt := Field{parts[2], parts[1]}
		switch parts[0] {
		case "rate":
			n, e := strconv.Atoi(parts[2])
			if e != nil || n < 8000 || n > 100000000 || j >= 1024 || len(c.Rates) >= 1024 {
				return c, bad
			}
			c.Rates = append(c.Rates, Field{parts[2] + " S/s", parts[2]})
		case "gain":
			if j >= 128 || len(c.Gains) >= 128 {
				return c, bad
			}
			c.Gains = append(c.Gains, opt)
		case "agc":
			if j >= 16 || len(c.AGCs) >= 16 {
				return c, bad
			}
			c.AGCs = append(c.AGCs, opt)
		default:
			return c, bad
		}
	}
	return c, nil
}
func hasOption(opts []Field, v string) bool {
	for _, x := range opts {
		if x.Value == v {
			return true
		}
	}
	return false
}
func (f *Form) probePlugin(ctx context.Context) {
	f.Caps = capabilities{}
	f.Gain = ""
	f.AGC = ""
	if f.Fields[11].Value == "" {
		return
	}
	caps, e := inspectPlugin(ctx, f.Fields[11].Value, f.Fields[10].Value)
	if e != nil {
		f.Caps.Warning = "Capabilities unavailable. Enter the sample rate manually. " + e.Error()
		return
	}
	f.Caps = caps
	if len(caps.Rates) > 0 {
		n, _ := Hertz(f.Fields[6].Value)
		rate := fmt.Sprint(n)
		if !hasOption(caps.Rates, rate) {
			rate = caps.Rates[0].Value
			if hasOption(caps.Rates, "2400000") {
				rate = "2400000"
			}
		}
		f.Fields[6].Value = rate
	}
}
func index(s string) *int {
	if s == "" {
		return nil
	}
	i, _ := strconv.Atoi(s)
	return &i
}
func partial(raw string) (capabilities, error) {
	s, _, ok := strings.Cut(strings.ReplaceAll(raw, "\r", ""), "\nGAIN\n")
	if !ok {
		before, _, got := strings.Cut(s, "\nAGC\n")
		if !got {
			return capabilities{}, fmt.Errorf("plugin query timed out")
		}
		c, e := parseCapabilities(before + "\nEND")
		c.Warning = "AGC query timed out. Using device-default controls."
		return c, e
	}
	c, e := parseCapabilities(s + "\nEND")
	c.Warning = "Gain query timed out. Using device-default gain."
	return c, e
}
