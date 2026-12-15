package webui

import (
	"math"
	"net/http/httptest"
	"skimmaster/internal/config"
	"strings"
	"testing"
)

func TestShortPath(t *testing.T) {
	a, ok := locate("FN42")
	if !ok || a.X != 1080 || a.Y != 470 {
		t.Fatal(a)
	}
	b, ok := locate("IO91wm")
	if !ok || math.Abs(b.W-20./24) > 1e-6 {
		t.Fatal(b)
	}
	_, km := shortPath(a, b)
	if km < 5100 || km > 5450 {
		t.Fatal(km)
	}
	for _, g := range []string{"RR73", "FN4", "ZZ99", "FN42YY", "R-21"} {
		if _, ok := locate(g); ok {
			t.Fatal(g)
		}
	}
	a, _ = locate("RJ90")
	b, _ = locate("AJ00")
	for range 2 {
		d, km := shortPath(a, b)
		if strings.Count(d, "M") != 2 || km < 220 || km > 224 || strings.Contains(d, "NaN") {
			t.Fatal(d, km)
		}
		a, b = b, a
	}
}
func TestMapMessages(t *testing.T) {
	row := func(mode, text string) Row { return Row{"", mode, "", "", "", text, ""} }
	rows := []Row{row("FT8", "K1ABC W9XYZ RR73"), row("FT4", "W9XYZ K1ABC -15"), row("FT8", "CQ DX K1ABC FN42"), row("WSPR", "W9XYZ EN50 37"), row("FT8", "CQ K2XYZ FN42"), row("FT4", "K2XYZ JA1ABC 73")}
	if m := plot(rows[:3]); len(m.Paths) != 0 || len(m.Squares) != 1 {
		t.Fatal(m)
	}
	m := plot(rows)
	if len(m.Paths) != 1 || len(m.Squares) != 2 || !strings.Contains(m.Paths[0].Label, "K1ABC") || !strings.Contains(m.Squares[1].Calls, "K2XYZ") {
		t.Fatal(m)
	}
	s, e := New(config.Default())
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range rows {
		s.state.messages.push(r)
	}
	for path, want := range map[string]string{"/messages": "<path d=\"M", "/messages/map": "W9XYZ", "/assets/world.svg": "Natural Earth", "/assets/map.js": "viewBox"} {
		rr := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
		if rr.Code != 200 || !strings.Contains(rr.Body.String(), want) {
			t.Error(path, rr.Code)
		}
	}
}
