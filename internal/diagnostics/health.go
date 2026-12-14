// Package diagnostics samples counters off the acquisition path.
package diagnostics

import (
	"math"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/worker"
	"time"
)

type Health struct {
	UTC                         time.Time
	Clock                       string
	IQHz, AFHz, FFTHz           float64
	BytesPerSecond, DropPercent float64
	ValidEvents, RejectedEvents uint64
}
type Monitor struct {
	at    time.Time
	last  spyclient.Stats
	bytes uint64
}

func Rate(delta uint64, elapsed float64) float64 {
	if elapsed <= 0 {
		return 0
	}
	return math.Round(float64(delta)*10/elapsed) / 10
}
func Percent(drop, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return 100 * float64(drop) / float64(total)
}
func (m *Monitor) Sample(now time.Time, s spyclient.Stats, ws []worker.Stats) Health {
	h := Health{UTC: now.UTC(), Clock: clockStatus()}
	var written, received, dropped uint64
	for _, w := range ws {
		written += w.WrittenBytes
		received += w.Received
		dropped += w.Dropped
		h.ValidEvents += w.Valid
		h.RejectedEvents += w.Malformed + w.Oversized
	}
	h.DropPercent = Percent(dropped, received)
	if !m.at.IsZero() {
		dt := now.Sub(m.at)
		if (now.UTC().Sub(m.at.UTC()) - dt).Abs() > time.Second {
			h.Clock = "clock step detected"
		}
		h.IQHz = Rate(s.IQ.Frames-m.last.IQ.Frames, dt.Seconds())
		h.AFHz = Rate(s.AF.Frames-m.last.AF.Frames, dt.Seconds())
		h.FFTHz = Rate(s.FFT.Frames-m.last.FFT.Frames, dt.Seconds())
		h.BytesPerSecond = Rate(written-m.bytes, dt.Seconds())
	}
	m.at = now
	m.last = s
	m.bytes = written
	return h
}
