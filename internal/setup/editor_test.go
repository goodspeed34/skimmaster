package setup

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
	"strings"
	"testing"
	"time"
)

func TestEditSettings(t *testing.T) {
	dir := t.TempDir()
	c := config.Default()
	rx := config.DefaultReceiver()
	c.Receiver = &rx
	c.Decoders = []config.Decoder{{ID: "old", Mode: "CW", Name: "Morse", Enabled: true, Input: &coverage.Input{Type: "IQ", Frequency: 14035000, Rate: 80000, Width: 70000}, Command: "secret-bin", Args: []string{"secret-arg"}, QueueCapacity: 7, WriteTimeout: config.Duration{Duration: time.Second}}}
	if err := Save(dir, c); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "config.json")
	changes := make(chan config.Config, 1)
	editor, err := Editor(file, dir, changes)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8080"
	request := func(method, from string, values url.Values, code int) string {
		t.Helper()
		r := httptest.NewRequest(method, origin+"/settings", strings.NewReader(values.Encode()))
		r.RemoteAddr = "127.0.0.1:40000"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", from)
		w := httptest.NewRecorder()
		editor.ServeHTTP(w, r)
		html := w.Body.String()
		if w.Code != code || strings.Contains(html, "secret-") {
			t.Fatal(w.Code, html)
		}
		if method == "GET" && !strings.Contains(html, "</html>") {
			t.Fatal("incomplete editor", html)
		}
		return html
	}
	token := func() string {
		html := request("GET", "", nil, 200)
		return regexp.MustCompile("name=\"csrf\" value=\"([^\"]+)\"").FindStringSubmatch(html)[1]
	}
	form := url.Values{"csrf": {token()}, "action": {"review"}, "center": {"7.1 MHz"}, "rate": {"1 MS/s"}, "copies": {"3"}, "use0": {"on"}, "frequency0": {"7035 kHz"}, "width0": {"70 kHz"}, "rate0": {"80 kS/s"}}
	request("POST", "https://wrong", form, 403)
	request("POST", origin, form, 303)
	request("POST", origin, form, 409)
	if !strings.Contains(request("GET", "", nil, 200), "1 ready") {
		t.Fatal("no preview")
	}
	before, _ := config.Load(file)
	if before.Frequency != rx.Frequency || len(changes) != 0 {
		t.Fatal("review wrote settings")
	}
	apply := url.Values{"csrf": {token()}, "action": {"apply"}}
	request(http.MethodPost, origin, apply, 303)
	if len(changes) != 1 {
		t.Fatal("reload not queued")
	}
	after, err := config.Load(file)
	if err != nil || after.CWCopies != 3 || after.Frequency != 7100000 || after.Decoders[0].Input.Frequency != 7035000 || after.Decoders[0].Command != "secret-bin" || after.Decoders[0].Args[0] != "secret-arg" || after.Decoders[0].QueueCapacity != 7 {
		t.Fatal(err, after)
	}
	form.Set("csrf", token())
	form.Set("center", "oops")
	request("POST", origin, form, 303)
	if !strings.Contains(request("GET", "", nil, 200), "Enter a center") {
		t.Fatal("missing feedback")
	}
}
