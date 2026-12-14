package webui

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"skimmaster/internal/config"
	"skimmaster/internal/worker"
	"strings"
	"testing"
	"time"
)

func TestAccess(t *testing.T) {
	c := config.Default()
	t.Setenv("SKIMMASTER_WEB_USER", "")
	t.Setenv("SKIMMASTER_WEB_PASSWORD", "")
	for _, addr := range []string{"localhost:8080", ":8080", "0.0.0.0:8080", "[::]:8080", "10.0.0.1:80", "127.0.0.1:bad"} {
		c.WebAddr = addr
		if _, err := New(c); err == nil {
			t.Fatal(addr)
		}
	}
	c.WebAddr = "[::ffff:127.0.0.1]:80"
	if _, err := New(c); err != nil {
		t.Fatal(err)
	}
	c.WebAddr = "0.0.0.0:8080"
	c.WebAuth = true
	if _, err := New(c); err == nil {
		t.Fatal("missing credentials")
	}
	t.Setenv("SKIMMASTER_WEB_USER", "admin")
	if _, err := New(c); err == nil {
		t.Fatal("missing password")
	}
	t.Setenv("SKIMMASTER_WEB_PASSWORD", "secret")
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/config", "/events", "/assets/events.js"} {
		req := httptest.NewRequest("GET", path, nil)
		rr := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rr, req)
		if rr.Code != 401 || rr.Header().Get("WWW-Authenticate") == "" {
			t.Fatal(rr.Code)
		}
	}
	req := httptest.NewRequest("GET", "/config", nil)
	req.SetBasicAuth("admin", "secret")
	rr := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rr, req)
	if rr.Code != 200 || strings.Contains(rr.Body.String(), "secret") {
		t.Fatal(rr.Code)
	}
}

func TestPages(t *testing.T) {
	s, err := New(fixture())
	if err != nil {
		t.Fatal(err)
	}
	s.state.ApplyEvent(worker.Event{DecoderID: "a", Record: worker.Record{Type: "spot", Callsign: "<script>oops</script>"}})
	s.state.UpdateWorkers([]worker.Stats{{ID: "a", LastStderr: "<script>oops</script>"}})
	server := httptest.NewServer(s.http.Handler)
	defer server.Close()
	for path, want := range map[string]string{"/": "Overview", "/overview": "&lt;script&gt;", "/noise": "Waiting", "/workers": "&lt;script&gt;", "/config": "••••", "/assets/style.css": "Tahoma", "/assets/events.js": "EventSource"} {
		res, e := http.Get(server.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(res.Body)
		res.Body.Close()
		body := string(data)
		if res.StatusCode != 200 || e != nil || !strings.Contains(body, want) || strings.Contains(body, "NEVER_RENDER") || strings.Contains(body, "<script>oops") {
			t.Fatal(path, res.StatusCode, e)
		}
	}
	for method, path := range map[string]string{"POST": "/workers", "GET": "/unknown"} {
		rr := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rr, httptest.NewRequest(method, path, nil))
		if rr.Code != map[string]int{"GET": 404, "POST": 405}[method] {
			t.Fatal(rr.Code)
		}
	}
}
func liveServer(t *testing.T) (*Server, string) {
	t.Helper()
	s, e := New(fixture())
	if e != nil {
		t.Fatal(e)
	}
	s.http.WriteTimeout = 10 * time.Millisecond
	s.ping = 30 * time.Millisecond
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	go s.http.Serve(ln)
	t.Cleanup(s.Shutdown)
	return s, "http://" + ln.Addr().String() + "/events"
}
func TestLive(t *testing.T) {
	s, url := liveServer(t)
	client := http.Client{Timeout: 3 * time.Second}
	for range 2 {
		res, e := client.Get(url)
		if e != nil {
			t.Fatal(e)
		}
		if res.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatal(res.Status)
		}
		reader := bufio.NewReader(res.Body)
		expect := func(want string) {
			for {
				line, e := reader.ReadString('\n')
				if e != nil {
					t.Fatal(want, e)
				}
				if strings.HasPrefix(line, want) {
					return
				}
			}
		}
		expect("event: snapshot")
		expect(": ping")
		s.broker.Publish(message("spot", Row{"K1ABC"}))
		expect("event: spot")
		res.Body.Close()
		deadline := time.Now().Add(time.Second)
		for s.broker.Count() != 0 {
			if time.Now().After(deadline) {
				t.Fatal("leaked subscriber")
			}
			time.Sleep(time.Millisecond)
		}
	}
	res, e := client.Get(url)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	msg := []byte(strings.Repeat("x", 1<<20))
	for range 40 {
		s.broker.Publish(msg)
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	s.Shutdown()
	if d := time.Since(start); d >= 500*time.Millisecond {
		t.Fatal(d)
	}
}
