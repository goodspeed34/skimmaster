package webui

import (
	"net/http/httptest"
	"skimmaster/internal/config"
	"skimmaster/internal/worker"
	"strings"
	"testing"
	"time"
)

func TestMessages(t *testing.T) {
	c := config.Default()
	c.Decoders = []config.Decoder{{ID: "rx", Mode: "FT8", Enabled: true}}
	c.DedupWindow.Duration = time.Minute
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	msg := "W9XYZ K1ABC -12"
	offset := int64(1200)
	e := worker.Event{Record: worker.Record{Type: "spot", Callsign: "K1ABC", Message: &msg, Offset: &offset}, Mode: "FT8", DecoderID: "rx", RF: 14075200, Timestamp: time.Now()}
	for range 205 {
		s.state.ApplyEvent(e)
	}
	e.Type = "decode"
	e.Callsign = ""
	msg = "HELLO <WORLD>"
	s.state.ApplyEvent(e)
	snap := s.state.Snapshot()
	if len(snap.Spots) != 1 || len(snap.Messages) != 200 || snap.Messages[0][5] != msg || snap.Messages[1][5] != "W9XYZ K1ABC -12" {
		t.Fatal("incorrect message history")
	}
	rr := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rr, httptest.NewRequest("GET", "/messages", nil))
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "HELLO &lt;WORLD&gt;") {
		t.Fatal(rr.Code, rr.Body.String()[:min(300, rr.Body.Len())])
	}
}
