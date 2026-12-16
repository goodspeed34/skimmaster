package webui

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"skimmaster/internal/diagnostics"
	"skimmaster/internal/schedule"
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
	editor     http.Handler
	control    atomicControl
	token      string
	exports    chan struct{}
	reference  diagnostics.Reference
	peer       string
	http       *http.Server
	state      *StateStore
	broker     Broker
	shutdownCh chan struct{}
	once       sync.Once
	ping       time.Duration
	pages      map[string]*template.Template
	view       page
	viewMu     sync.RWMutex
}
type page struct {
	Map                                          geography
	HideOutside, RunningOnly                     bool
	Editable                                     bool
	WorkerTotal                                  int
	Token                                        string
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
	copies := cfg.CWCopies
	if copies == 0 {
		copies = 2
	}
	v.Settings = append(v.Settings, Row{"Bundled CW confirmation", fmt.Sprintf("%d matching copies", copies)})
	v.Settings = append(v.Settings, Row{"Spot file", cfg.Sinks.File}, Row{"Format", cfg.Sinks.Format}, Row{"Rotation bytes", str(cfg.Sinks.MaxBytes)}, Row{"Local cluster", cfg.Sinks.Telnet}, Row{"Station", cfg.Sinks.Station})
	for _, d := range cfg.Decoders {
		v.Decoders = append(v.Decoders, Row{d.ID, d.Mode, str(d.Enabled), d.Command, arguments(d.Args), str(d.QueueCapacity), d.WriteTimeout.String(), d.Adapter})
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
	s := &Server{token: rand.Text(), exports: make(chan struct{}, MaxExports), peer: cfg.TimeReference, state: NewState(cfg), shutdownCh: make(chan struct{}), ping: 15 * time.Second, pages: map[string]*template.Template{}, view: display(cfg)}
	mux := http.NewServeMux()
	for _, name := range []string{"overview", "cw", "messages", "channels", "workers", "noise", "config"} {
		t, err := template.ParseFS(files, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		s.pages[name] = t
		mux.HandleFunc("GET /"+name, s.render(name))
	}
	mux.HandleFunc("GET /{$}", s.render("overview"))
	mux.HandleFunc("GET /events", s.events)
	for _, path := range []string{"/spots.csv", "/spots.json", "/spots.adi"} {
		mux.HandleFunc("GET "+path, s.export)
	}
	mux.HandleFunc("GET /schedule/token", s.scheduleAction)
	mux.HandleFunc("POST /schedule/resume", s.scheduleAction)
	mux.HandleFunc("GET /diag", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		snap := s.state.Snapshot()
		for _, ch := range snap.Channels {
			snap.Status["channel."+ch[0]] = strings.Join(ch[1:], " | ")
		}
		for _, worker := range snap.Workers {
			snap.Status["slots."+worker[0]] = strings.Join(worker[20:], " | ")
			snap.Status["worker."+worker[0]] = strings.Join([]string{worker[2], worker[3], worker[4], worker[5], worker[6], worker[19]}, " | ")
		}
		json.NewEncoder(w).Encode(snap.Status)
	})
	mux.HandleFunc("GET /messages/map", func(w http.ResponseWriter, r *http.Request) {
		s.state.mu.RLock()
		rows := s.state.messages.recent()
		s.state.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(plot(rows))
	})
	for _, file := range []string{"style.css", "station.css", "panels.js", "events.js", "world.svg", "map.js"} {
		mux.Handle("GET /assets/"+file, http.FileServerFS(files))
	}
	u, p := sha256.Sum256([]byte(user)), sha256.Sum256([]byte(pass))
	auth := cfg.WebAuth
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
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
		if (r.URL.Path == "/settings" || r.URL.Path == "/scheduler") && s.editor != nil {
			s.editor.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && !(r.Method == "POST" && r.URL.Path == "/schedule/resume") {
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
		s.viewMu.RLock()
		v := s.view
		v.Editable = s.editor != nil
		v.Title = name
		v.Token = s.token
		v.Snapshot = s.state.Snapshot()
		s.viewMu.RUnlock()
		if name == "messages" {
			v.Map = plot(v.Messages)
		}
		if name == "workers" {
			q := r.URL.Query()
			v.filterWorkers(q.Get("hide_outside") == "1", q.Get("running") == "1")
		}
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

type Acquisition interface {
	State() spyclient.State
	Stats() spyclient.Stats
}

func (s *Server) collect(ctx context.Context, c Acquisition, m *worker.Manager, tap <-chan worker.Event) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var monitor diagnostics.Monitor
	streams := s.view.Streams
	if pool, ok := c.(interface{ Streams() string }); ok {
		streams = pool.Streams()
	}
	haveSample := false
	poll := func() {
		stats := make([]worker.Stats, 0, len(m.Workers))
		for _, w := range m.Workers {
			stats = append(stats, w.Stats())
		}
		s.state.UpdateWorkers(stats)
		conn := ConnectionSnapshot{State: c.State().String(), Streams: c.Stats(), Tap: m.TelemetryDrops(), Drops: s.broker.drops.Load(), Clients: s.broker.Count(), File: "off", Telnet: "off"}
		if m.SpotSink != nil {
			conn.File, conn.Telnet, conn.SinkDrops = m.SpotSink.Stats()
		}
		conn.Health = monitor.Sample(time.Now(), conn.Streams, stats)
		if offset := s.reference.Status(); offset != "" {
			conn.Health.Clock = offset
		}
		conn.Cadence = "receiving"
		if conn.State != "streaming" {
			conn.Cadence = conn.State
		} else if !haveSample {
			conn.Cadence = "sampling"
		} else {
			var missing []string
			for _, v := range []struct {
				name string
				hz   float64
			}{{"IQ", conn.Health.IQHz}, {"AF", conn.Health.AFHz}, {"FFT", conn.Health.FFTHz}} {
				if strings.Contains(streams, v.name) && v.hz == 0 {
					missing = append(missing, v.name)
				}
			}
			if len(missing) > 0 {
				conn.Cadence = "no frames: " + strings.Join(missing, ", ")
			}
		}
		haveSample = true
		s.state.UpdateConnection(conn)
		if pool, ok := c.(interface{ Rows() [][]string }); ok {
			s.UpdateChannels(pool.Rows())
		}
		if s.broker.Count() > 0 {
			snap := s.state.Snapshot()
			if s.state.window > 0 || len(snap.CWSpots) > 0 {
				s.broker.Publish(message("spots", snap.StationLog))
			}
			s.broker.Publish(message("cw", []any{snap.CW, snap.CWSpots}))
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
				row, decoded := s.state.apply(e)
				if s.broker.Count() == 0 {
					continue
				}
				if decoded != nil {
					s.broker.Publish(message("decode", decoded))
				}
				if row != nil && s.state.window == 0 {
					s.broker.Publish(message("spot", row))
				}
			}
		case <-tick.C:
			poll()
		}
	}
}

// Run binds before starting acquisition. Web and decoder shutdown proceed concurrently.
func (s *Server) Run(parent context.Context, c Acquisition, m *worker.Manager, acquire func(context.Context) error) error {
	return s.Listen(parent, func(ctx context.Context) error {
		return s.Observe(ctx, c, m, acquire)
	})
}
func (s *Server) Observe(ctx context.Context, c Acquisition, m *worker.Manager, acquire func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	tap := m.EnableTelemetry()
	done := make(chan struct{})
	go func() { defer close(done); s.collect(ctx, c, m, tap) }()
	err := acquire(ctx)
	cancel()
	<-done
	return err
}

// SetEditor is called before Listen, only for a loopback console.
func (s *Server) SetEditor(h http.Handler) { s.editor = h }

func (s *Server) Listen(parent context.Context, acquire func(context.Context) error) error {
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
	var wg sync.WaitGroup
	wg.Go(func() { s.reference.Run(ctx, s.peer) })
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

// Activate is called between joined collectors. Keep bounded spots across
// targets and reset decoder-specific measurements at the tuning boundary.
func (s *Server) Activate(cfg config.Config, d schedule.Decision) {
	cfg.WebAddr = s.Addr()
	view := display(cfg)
	if r := cfg.Receiver; r != nil {
		view.Settings = append(view.Settings, Row{"Directory", cfg.Directory}, Row{"Receiver", fmt.Sprintf("%s · %s · %d clients", r.Mode, r.Device, r.Max)})
		for _, d := range cfg.Decoders {
			view.Settings = append(view.Settings, Row{d.ID + " " + d.Name, fmt.Sprint(d.Input)})
		}
	}
	view.Settings = append(view.Settings, Row{"Dwell / cooldown", cfg.MinDwell.String() + " / " + cfg.Cooldown.String()}, Row{"Limits", Limits(cfg)})
	view.Settings = append(view.Settings, Row{"Spot deduplication", cfg.DedupWindow.String()}, Row{"Time reference", cfg.TimeReference})
	for _, profile := range cfg.Profiles {
		target, err := cfg.Target(profile.Name)
		if err != nil {
			continue
		}
		var ids []string
		for _, decoder := range target.Decoders {
			if decoder.Enabled {
				ids = append(ids, decoder.ID)
			}
		}
		view.Settings = append(view.Settings, Row{"Profile · " + profile.Name, fmt.Sprintf("%s · %d Hz %s · %s", target.Address, target.Frequency, target.Sideband, strings.Join(ids, ", "))})
	}
	if cfg.SchedulePaused {
		view.Settings = append(view.Settings, Row{"Scheduler", "Paused · windows retained"})
	}
	for _, r := range cfg.Schedule {
		days := strings.Join(r.Days, ", ")
		if days == "" {
			days = "Daily"
		}
		view.Settings = append(view.Settings, Row{"UTC · " + r.Profile, fmt.Sprintf("%s %s–%s", days, r.Start, r.End)})
	}
	fresh := NewState(cfg)
	s.viewMu.Lock()
	s.view = view
	x := s.state
	x.mu.Lock()
	x.frequency, x.address, x.sideband = fresh.frequency, fresh.address, fresh.sideband
	x.ids, x.dec = fresh.ids, fresh.dec
	x.cw = nil
	x.calls = fresh.calls
	if ctl := s.control.Load(); ctl != nil {
		now := ctl.At(time.Now())
		now.Profile = d.Profile
		d = now
	}
	x.profile = d
	x.transition = "active"
	x.listener = cfg.WebAddr
	x.auth = str(cfg.WebAuth)
	x.limits = Limits(cfg)
	x.conn = ConnectionSnapshot{State: "connecting"}
	x.mu.Unlock()
	s.viewMu.Unlock()
	s.broker.Publish(message("snapshot", x.Snapshot()))
}
func (s *Server) Switching() {
	s.state.mu.Lock()
	s.state.transition = "draining"
	s.state.mu.Unlock()
	s.broker.Publish(message("status", s.state.Snapshot().Status))
}
func (v *page) filterWorkers(outside, running bool) {
	v.HideOutside, v.RunningOnly = outside, running
	v.WorkerTotal = len(v.Workers)
	// Snapshot owns its rows. Leave shared telemetry and diagnostics untouched.
	visible := v.Workers[:0]
	for _, row := range v.Workers {
		if outside && row[19] == "out of range" || running && row[3] != "running" {
			continue
		}
		visible = append(visible, row)
	}
	v.Workers = visible
}

// StationStyles shares the embedded settings stylesheet with first-run setup.
func StationStyles(w http.ResponseWriter, r *http.Request) {
	http.FileServerFS(files).ServeHTTP(w, r)
}
