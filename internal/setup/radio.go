package setup

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
	"skimmaster/internal/spyclient"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Mirror the paired EasySpyServ Config.Limits for actionable preflight errors.
func checkRadio(r config.Receiver) error {
	if r.Mode != "managed" {
		return nil
	}
	var label, tool string
	var low, high, minRate, maxRate uint32
	switch r.Device {
	case "rtl", "rtl_tcp":
		label = "RTL-SDR"
		tool = "rtl_sdr"
		low, high, minRate, maxRate = 24000000, 1766000000, 900001, 3200000
		if r.Device == "rtl_tcp" {
			label = "RTL over TCP"
			tool = ""
		}
	case "hackrf":
		label = "HackRF"
		tool = "hackrf_transfer"
		low, high, minRate, maxRate = 1000000, 4000000000, 2000000, 20000000
	default:
		return nil
	}
	var issues []string
	if r.Frequency < low || r.Frequency > high {
		issues = append(issues, fmt.Sprintf("Center %d Hz is outside %d–%d Hz. Try 100 MHz.", r.Frequency, low, high))
	}
	if r.Rate < minRate || r.Rate > maxRate {
		issues = append(issues, fmt.Sprintf("Rate %d S/s is outside %d–%d S/s. Try 2.4 MS/s.", r.Rate, minRate, maxRate))
	}
	if tool != "" {
		if _, e := exec.LookPath(tool); e != nil {
			issues = append(issues, "Cannot find "+tool+" on PATH. Install the "+label+" command-line tools, add their bin directory to PATH and restart Skim Master.")
		}
	} else {
		host, port, e := net.SplitHostPort(r.Upstream)
		n, err := strconv.ParseUint(port, 10, 16)
		if e != nil || host == "" || err != nil || n == 0 {
			issues = append(issues, "Enter the RTL server as host:port, for example 127.0.0.1:1234.")
		}
	}
	if len(issues) > 0 {
		return fmt.Errorf("%s\n%s", label, strings.Join(issues, "\n"))
	}
	return nil
}

// The control listener can be ready before a device has produced any samples.
func frame(ctx context.Context, c config.Config) error {
	r := c.Receiver
	ch := spyclient.Channel{Input: coverage.Input{Type: "FFT", Frequency: r.Frequency, Rate: r.Rate}, Center: r.Frequency, RateHz: r.Rate}
	client, e := spyclient.NewChannel(c, ch, new(atomic.Uint64))
	if e != nil {
		return e
	}
	life, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); client.Run(life) }()
	defer func() {
		stop()
		<-done
		for f := range client.FFT() {
			f.Release()
		}
	}()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case f := <-client.FFT():
			if f != nil {
				f.Release()
				return nil
			}
			return fmt.Errorf("receiver stopped before the first spectrum frame")
		case <-ctx.Done():
			return fmt.Errorf("no spectrum frame within the test timeout")
		case <-tick.C:
			if client.State() != spyclient.Backoff {
				continue
			}
			if r.Device == "rtl_tcp" {
				stop()
				<-done
				conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", r.Upstream)
				if err != nil {
					return fmt.Errorf("RTL server connection failed: %w", err)
				}
				conn.Close()
				return fmt.Errorf("TCP port %s accepts connections but no RTL samples arrived", r.Upstream)
			}
			return fmt.Errorf("%s stream at %d Hz, %d S/s disconnected before the first spectrum frame", r.Device, r.Frequency, r.Rate)
		}
	}
}
