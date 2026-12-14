package setup

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"skimmaster/internal/config"
	"strings"
	"testing"
)

func TestStore(t *testing.T) {
	dir := t.TempDir()
	l, e := Lock(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	if l2, e := Lock(dir); e == nil {
		l2.Close()
		t.Fatal("second lock")
	}
	if e = CLI(dir, strings.NewReader(strings.Repeat("\n", 16)+"SAVE\n"), io.Discard); e != nil {
		t.Fatal(e)
	}
	check := func() {
		c, e := config.Load(filepath.Join(dir, "config.json"))
		if e != nil || c.Schema != 1 || c.Frequency != 14100000 || c.Receiver.Startup.String() != "15s" {
			t.Fatal(c, e)
		}
	}
	check()
	if Save(dir, config.Config{}) == nil {
		t.Fatal("invalid update")
	}
	check()
	if n, e := Hertz("14.074 MHz"); n != 14074000 || e != nil {
		t.Fatal(n, e)
	}
	if _, e := Hertz("14.0740001 MHz"); e == nil {
		t.Fatal("rounded")
	}
}
func TestSetupToken(t *testing.T) {
	w := newWizard(t.TempDir())
	u := "http://127.0.0.1:8080"
	send := func(ticket string) int {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", u+"/setup", strings.NewReader(url.Values{"ticket": {ticket}, "csrf": {w.CSRF}}.Encode()))
		req.Header.Set("Origin", u)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w.ServeHTTP(rr, req)
		return rr.Code
	}
	key := w.ticket
	if send("bad") != 403 || send(key) != 303 || send(key) != 403 {
		t.Fatal("token")
	}
}
func TestBrowserSave(t *testing.T) {
	dir := t.TempDir()
	w := newWizard(dir)
	urlBase := "http://127.0.0.1:8080"
	w.cookie = "test-cookie"
	w.add()
	form := url.Values{"csrf": {w.CSRF}, "action": {"save"}}
	for i, fields := range append([][]Field{w.Fields}, w.Rows...) {
		for j, x := range fields {
			form.Set(fmt.Sprintf("v%d_%d", i, j), x.Value)
		}
	}
	send := func(method, origin string) int {
		r := httptest.NewRequest(method, urlBase+"/setup", strings.NewReader(form.Encode()))
		r.AddCookie(&http.Cookie{Name: "station_setup", Value: w.cookie})
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		rr := httptest.NewRecorder()
		w.ServeHTTP(rr, r)
		if method == "GET" && !strings.Contains(rr.Body.String(), "14.074 MHz") {
			t.Fatal(rr.Body.String())
		}
		return rr.Code
	}
	if send("GET", "") != 200 || send("POST", "http://other") != 403 || send("POST", urlBase) != 303 || send("POST", urlBase) != 410 {
		t.Fatal("invalid setup lifecycle")
	}
	c, e := config.Load(filepath.Join(dir, "config.json"))
	if e != nil || len(c.Decoders) != 1 || c.Decoders[0].Input.Frequency != 14074000 {
		t.Fatal(e)
	}
}
