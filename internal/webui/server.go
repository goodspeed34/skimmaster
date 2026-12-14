package webui

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"skimmaster/internal/config"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/worker"
)

//go:embed templates/*.html assets/*
var files embed.FS

type Server struct {
	http       *http.Server
	state      *StateStore
	broker     Broker
	shutdownCh chan struct{}
	once       sync.Once
	ping       time.Duration
	pages      map[string]*template.Template
	view       page
}
type page struct {
	Title, Address, Frequency, Sideband, Streams string
	Settings, Decoders                           []Row
	Snapshot
}

// Only expose numeric values for known non-secret options.
func arguments(args []string) string {
	result := make([]string, 0, len(args))
	for _, arg := range args {
		key, value, _ := strings.Cut(arg, "=")
		switch key {
		case "-chunk", "-stall-after", "-exit-after", "-exit-code", "-offset-hz", "-malformed-every", "-trailing-every", "-oversize-every":
			if _, err := strconv.ParseInt(value, 10, 64); err == nil {
				result = append(result, arg)
				continue
			}
		case "-delay":
			if _, err := time.ParseDuration(value); err == nil {
				result = append(result, arg)
				continue
			}
		}
		result = append(result, "••••")
	}
	return strings.Join(result, " ")
}
func display(cfg config.Config) page {
	v := page{Address: cfg.Address, Frequency: frequency(int64(cfg.Frequency)), Sideband: cfg.Sideband, Streams: strings.Join(cfg.Streams, " · ")}
	v.Settings = []Row{{"Spy Server", cfg.Address}, {"Carrier", v.Frequency + " kHz"}, {"Sideband", cfg.Sideband}, {"Streams", v.Streams}, {"IQ / AF format", cfg.IQFormat + " / " + cfg.AFFormat}, {"Audio rate", str(cfg.AFRate) + " Hz"}, {"Queues · IQ / AF / FFT", fmt.Sprintf("%d / %d / %d", cfg.IQQueue, cfg.AFQueue, cfg.FFTQueue)}, {"Connect / read timeout", cfg.ConnectTimeout.String() + " / " + cfg.ReadTimeout.String()}, {"Reconnect range", cfg.InitialDelay.String() + " – " + cfg.MaxDelay.String()}, {"Web listener", cfg.WebAddr}, {"Basic authentication", str(cfg.WebAuth)}}
	v.Settings = append(v.Settings, Row{"Spot file", cfg.Sinks.File}, Row{"Format", cfg.Sinks.Format}, Row{"Rotation bytes", str(cfg.Sinks.MaxBytes)}, Row{"Local cluster", cfg.Sinks.Telnet}, Row{"Station", cfg.Sinks.Station})
	for _, d := range cfg.Decoders {
		v.Decoders = append(v.Decoders, Row{d.ID, d.Mode, str(d.Enabled), d.Command, arguments(d.Args), str(d.QueueCapacity), d.WriteTimeout.String()})
	}
	return v
}

func New(cfg config.Config) (*Server, error) {
	host, port, err := net.SplitHostPort(cfg.WebAddr)
	if err != nil {
		return nil, fmt.Errorf("web_addr: %w", err)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return nil, fmt.Errorf("web_addr requires a literal IP address")
	}
	if _, err = strconv.ParseUint(port, 10, 16); err != nil {
		return nil, fmt.Errorf("invalid web port")
	}
	if !ip.Unmap().IsLoopback() && !cfg.WebAuth {
		return nil, fmt.Errorf("non-loopback web_addr requires web_auth and a TLS proxy")
	}
	user, pass := os.Getenv("SKIMMASTER_WEB_USER"), os.Getenv("SKIMMASTER_WEB_PASSWORD")
	if cfg.WebAuth && (user == "" || pass == "" || strings.Contains(user, ":")) {
		return nil, fmt.Errorf("web_auth requires SKIMMASTER_WEB_USER (without colon) and SKIMMASTER_WEB_PASSWORD")
	}
	s := &Server{state: NewState(cfg), shutdownCh: make(chan struct{}), ping: 15 * time.Second, pages: map[string]*template.Template{}, view: display(cfg)}
	mux := http.NewServeMux()
	for _, name := range []string{"overview", "workers", "noise", "config"} {
		t, err := template.ParseFS(files, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		s.pages[name] = t
		mux.HandleFunc("GET /"+name, s.render(name))
	}
	mux.HandleFunc("GET /{$}", s.render("overview"))
	mux.HandleFunc("GET /events", s.events)
	for _, file := range []string{"style.css", "events.js"} {
		mux.Handle("GET /assets/"+file, http.FileServerFS(files))
	}
	u, p := sha256.Sum256([]byte(user)), sha256.Sum256([]byte(pass))
	auth := cfg.WebAuth
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if auth {
			a, b, ok := r.BasicAuth()
			x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
			if subtle.ConstantTimeCompare(x[:], u[:])&subtle.ConstantTimeCompare(y[:], p[:]) != 1 || !ok {
				h.Set("WWW-Authenticate", `Basic realm="Skim Master"`)
				http.Error(w, "Authentication required", 401)
				return
			}
		}
		if r.Method != http.MethodGet {
			h.Set("Allow", "GET")
			http.Error(w, "GET only", 405)
			return
		}
		mux.ServeHTTP(w, r)
	})
	s.http = &http.Server{Addr: cfg.WebAddr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	return s, nil
}
func (s *Server) render(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := s.view
		v.Title = name
		v.Snapshot = s.state.Snapshot()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := s.pages[name].ExecuteTemplate(w, "layout.html", v); err != nil {
			log.Printf("web template: %v", err)
		}
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil {
		http.Error(w, "Streaming unsupported", 500)
		return
	}
	sub := s.broker.Subscribe()
	if sub == nil {
		http.Error(w, "Subscriber capacity reached", 503)
		return
	}
	defer s.broker.Unsubscribe(sub)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	send := func(msg []byte) bool {
		if rc.SetWriteDeadline(time.Now().Add(2*time.Second)) != nil {
			return false
		}
		if _, err := w.Write(msg); err != nil {
			return false
		}
		if rc.Flush() != nil {
			return false
		}
		return rc.SetWriteDeadline(time.Time{}) == nil
	}
	if !send(message("snapshot", s.state.Snapshot())) {
		return
	}
	ticker := time.NewTicker(s.ping)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.shutdownCh:
			return
		case <-ticker.C:
			if !send([]byte(": ping\n\n")) {
				return
			}
		case msg, ok := <-sub.ch:
			if !ok {
				return
			}
			if s.broker.resync(sub) {
				msg = message("snapshot", s.state.Snapshot())
			}
			if !send(msg) {
				return
			}
		}
	}
}
func (s *Server) Shutdown() {
	s.once.Do(func() {
		close(s.shutdownCh)
		s.broker.CloseAll()
		ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
		defer cancel()
		if err := s.http.Shutdown(ctx); err != nil {
			s.http.Close()
		}
	})
}

func (s *Server) collect(ctx context.Context, c *spyclient.Client, m *worker.Manager, tap <-chan worker.Event) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	poll := func() {
		stats := make([]worker.Stats, 0, len(m.Workers))
		for _, w := range m.Workers {
			stats = append(stats, w.Stats())
		}
		s.state.UpdateWorkers(stats)
		conn := ConnectionSnapshot{State: c.State().String(), Streams: c.Stats(), Drops: m.TelemetryDrops() + s.broker.drops.Load(), Clients: s.broker.Count(), File: "off", Telnet: "off"}
		if m.SpotSink != nil {
			conn.File, conn.Telnet, conn.SinkDrops = m.SpotSink.Stats()
		}
		s.state.UpdateConnection(conn)
		if s.broker.Count() > 0 {
			snap := s.state.Snapshot()
			s.broker.Publish(message("worker", snap.Workers))
			s.broker.Publish(message("noise", snap.Noise))
			s.broker.Publish(message("status", snap.Status))
		}
	}
	poll()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.shutdownCh:
			return
		case e := <-tap:
			if e.Current() {
				if row := s.state.ApplyEvent(e); row != nil && s.broker.Count() > 0 {
					s.broker.Publish(message("spot", row))
				}
			}
		case <-tick.C:
			poll()
		}
	}
}

// Run binds before starting acquisition. Web and decoder shutdown proceed concurrently.
func (s *Server) Run(parent context.Context, c *spyclient.Client, m *worker.Manager, acquire func(context.Context) error) error {
	ln, err := net.Listen("tcp", s.http.Addr)
	if err != nil {
		return err
	}
	s.http.Addr = ln.Addr().String()
	for _, row := range s.view.Settings {
		if row[0] == "Web listener" {
			row[1] = s.http.Addr
		}
	}
	log.Printf("web console listening on %s", s.http.Addr)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	tap := m.EnableTelemetry()
	var wg sync.WaitGroup
	wg.Go(func() { s.collect(ctx, c, m, tap) })
	var serveErr error
	wg.Go(func() { serveErr = s.http.Serve(ln); cancel() })
	wg.Go(func() { <-ctx.Done(); s.Shutdown() })
	err = acquire(ctx)
	cancel()
	wg.Wait()
	if serveErr != nil && serveErr != http.ErrServerClosed {
		return serveErr
	}
	return err
}

// Addr reports the bound listener address after acquisition starts.
func (s *Server) Addr() string { return s.http.Addr }
