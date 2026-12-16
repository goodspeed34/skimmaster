package webui

import (
	"net/http/httptest"
	"skimmaster/internal/config"
	"skimmaster/internal/worker"
	"strings"
	"testing"
	"time"
)

func TestOperatorViews(t *testing.T) {
	c := config.Default()
	c.Decoders = []config.Decoder{{ID: "cw", Mode: "CW", Enabled: true}, {ID: "ft", Mode: "FT8", Enabled: true}}
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	msg := "CQ <DX>"
	offset := int64(1200)
	dt, snr := 0.24, -12.
	e := worker.Event{Mode: "CW", DecoderID: "cw", Timestamp: time.Now(), Record: worker.Record{Type: "decode", Message: &msg, Offset: &offset, SNR: &snr}}
	for i := 1; i <= 210; i++ {
		e.Track = uint64(i)
		e.RF = int64(7030000 - i)
		s.state.ApplyEvent(e)
	}
	s.state.ApplyEvent(e)
	snap := s.state.Snapshot()
	if len(snap.CW) != 200 || snap.CW[0][0] != "7029.790" || len(snap.Messages)+len(snap.Spots) != 0 {
		t.Fatal("CW isolation or ordering")
	}
	e.Mode = "FT8"
	e.DecoderID = "ft"
	e.DT = &dt
	e.SlotMS = 15000
	s.state.ApplyEvent(e)
	for path, want := range map[string]string{"/cw": "CQ &lt;DX&gt;", "/messages": "00:00:15.0"} {
		rr := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
		if !strings.Contains(rr.Body.String(), want) || !strings.Contains(rr.Body.String(), "</html>") {
			t.Error(path)
		}
	}
	if s.state.Snapshot().Messages[0][7] != "+0.24" {
		t.Fatal("DT")
	}
}
