package worker

import (
	"io"
	"skimmaster/internal/router"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTelemetryIsolation(t *testing.T) {
	w := fixture(io.Discard)
	w.src = router.Source{Generation: 1}
	w.id = 1
	m := w.manager
	tap := m.EnableTelemetry()
	s := session{w, w.src, 1, 99}
	for i := range 1000 {
		e, err := s.decode([]byte(`{"type":"spot","callsign":"K1ABC","offset_hz":0,"snr_db":-5,"wpm":20}`))
		if err != nil {
			t.Fatal(err)
		}
		m.publish(e)
		got := <-m.events
		if *got.SNR != -5 || *got.WPM != 20 {
			t.Fatal(i)
		}
	}
	if len(tap) != 256 || m.TelemetryDrops() != 744 || w.eventDrops.Load() != 0 {
		t.Fatal(m.TelemetryDrops())
	}
	s.read(strings.NewReader("first\n"+strings.Repeat("中", 200)+"\n"), true)
	if got := w.Stats().LastStderr; len(got) != 510 || !utf8.ValidString(got) {
		t.Fatal(got)
	}
}
