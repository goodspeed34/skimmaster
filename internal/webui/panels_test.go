package webui

import (
	"net/http/httptest"
	"regexp"
	"skimmaster/internal/config"
	"strings"
	"testing"
)

func TestConsolePanels(t *testing.T) {
	s, err := New(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	panel := regexp.MustCompile(`<details class="panel" id="([^"]+)"(?: open)?><summary>(?:<h[12]>)?([^<]+)`)
	for path, labels := range map[string][]string{
		"/cw":       {"Live CW decoding", "CW callsign spots", "CW signal filters"},
		"/messages": {"FTx Messages", "Station map"},
		"/overview": {"Overview", "Export spots"},
		"/noise":    {"Noise floor"},
		"/channels": {"Receiver channels"},
		"/workers":  {"Workers"},
		"/config":   {"Configuration", "Decoders"},
	} {
		rr := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
		html := rr.Body.String()
		matches := panel.FindAllStringSubmatch(html, -1)
		if rr.Code != 200 || len(matches) != strings.Count(html, "</details>") || !strings.Contains(html, "/assets/panels.js") {
			t.Errorf("%s incomplete panel rendering", path)
		}
		ids := map[string]bool{}
		for _, m := range matches {
			if ids[m[1]] {
				t.Errorf("%s repeats %s", path, m[1])
			}
			ids[m[1]] = true
		}
		for _, label := range append(labels, "Navigation", "Receiver", "Schedule", "Diagnostics") {
			found := false
			for _, m := range matches {
				if strings.HasPrefix(m[2], label) {
					found = true
				}
			}
			if !found {
				t.Errorf("%s missing panel %s", path, label)
			}
		}
	}
}
