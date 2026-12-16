package main

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"skimmaster/internal/cwspots"
	"skimmaster/internal/router"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/worker"
)

type console struct{ io.Writer }

// Each acquisition gets its own history, independent of the web telemetry tap.
type stationConsole struct {
	console
	calls cwspots.Book[struct{}]
}

func (c *stationConsole) WriteEvent(e worker.Event) error {
	if e.Mode == "CW" && e.Type == "spot" && strings.TrimSpace(e.Callsign) != "" &&
		!c.calls.Observe(e.RF, e.Callsign, e.Timestamp, struct{}{}) {
		return nil
	}
	return c.console.WriteEvent(e)
}

// Keep decoder-supplied text on one line without terminal control sequences.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)
}

func (c console) WriteEvent(e worker.Event) error {
	var text string
	if e.Mode == "CW" {
		if e.Type != "spot" || strings.TrimSpace(e.Callsign) == "" {
			return nil
		}
		text = plain(e.Callsign)
	} else if e.Message != nil {
		text = plain(*e.Message)
	}
	stamp := e.Timestamp.UTC().Format("15:04:05")
	switch e.Type {
	case "noise":
		return nil // continuous levels belong on the noise page
	case "status":
		if text == "slot complete" {
			return nil
		}
		_, err := fmt.Fprintf(c, "%s UTC  %-4s  %-16s  %s\n", stamp, plain(e.Mode), plain(e.DecoderID), text)
		return err
	}
	if text == "" {
		text = plain(e.Callsign)
	}
	var line strings.Builder
	if e.Mode == "CW" {
		fmt.Fprintf(&line, "%s UTC  %-4s  %10s kHz  ", stamp, e.Mode, router.CWDisplayKHz(e.RF))
	} else {
		fmt.Fprintf(&line, "%s UTC  %-4s  %10.3f kHz  ", stamp, plain(e.Mode), float64(e.RF)/1000)
	}
	if e.SNR != nil {
		fmt.Fprintf(&line, "%+5.1f dB  ", *e.SNR)
	} else {
		line.WriteString("          ")
	}
	if e.WPM != nil {
		fmt.Fprintf(&line, "%4.1f WPM  ", *e.WPM)
	}
	if e.DT != nil {
		fmt.Fprintf(&line, "DT %+.2f s  ", *e.DT)
	}
	fmt.Fprintf(&line, "%-28s  %s", text, plain(e.DecoderID))
	if e.Offset != nil && e.Mode != "CW" {
		fmt.Fprintf(&line, "  AF %d Hz", *e.Offset)
	}
	if e.Drift != nil {
		fmt.Fprintf(&line, "  drift %+.1f Hz", *e.Drift)
	}
	if e.SlotMS > 0 {
		fmt.Fprintf(&line, "  slot %s", time.UnixMilli(e.SlotMS).UTC().Format("15:04:05.0"))
	}
	line.WriteByte('\n')
	_, err := io.WriteString(c.Writer, line.String())
	return err
}
func frameSummary(s spyclient.Stats) string {
	return fmt.Sprintf("Frames received | IQ %d, audio %d, spectrum %d | %d dropped", s.IQ.Frames, s.AF.Frames, s.FFT.Frames, s.IQ.Drops+s.AF.Drops+s.FFT.Drops)
}
