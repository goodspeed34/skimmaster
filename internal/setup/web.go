package setup

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"skimmaster/internal/webui"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed setup.html
var page string

type wizard struct {
	mu                sync.Mutex
	managed, external [2]string
	Copies            int
	Band              string
	Advanced          bool
	Form
	CSRF                string
	ticket, cookie, dir string
	Auth                bool
	done                chan struct{}
	saved               bool
	tpl                 *template.Template
}

func newWizard(dir string) *wizard {
	form := NewForm()
	form.Dir = dir
	return &wizard{Form: form, Copies: 2, Band: "20m", CSRF: rand.Text(), ticket: rand.Text(), dir: dir, done: make(chan struct{}), tpl: template.Must(template.New("setup").Funcs(template.FuncMap{"bands": bands, "inc": func(i int) int { return i + 1 }}).Parse(page))}
}
func same(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func (w *wizard) ServeHTTP(out http.ResponseWriter, r *http.Request) {
	h := out.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	host, _, _ := net.SplitHostPort(r.Host)
	if !net.ParseIP(host).IsLoopback() && host != "localhost" {
		http.Error(out, "loopback only", 403)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/assets/station.css" {
		webui.StationStyles(out, r)
		return
	}
	if r.URL.Path == "/" {
		http.Redirect(out, r, "/setup", 303)
		return
	}
	if r.URL.Path != "/setup" {
		http.NotFound(out, r)
		return
	}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(out, r.Body, 256<<10)
		if r.Header.Get("Origin") != "http://"+r.Host || r.ParseForm() != nil || !same(w.CSRF, r.PostForm.Get("csrf")) {
			http.Error(out, "invalid submission", 403)
			return
		}
	} else if r.Method != "GET" {
		http.Error(out, "method", 405)
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.saved {
		http.Error(out, "initialized", 410)
		return
	}
	cookie, e := r.Cookie("station_setup")
	w.Auth = e == nil && same(w.cookie, cookie.Value)
	if r.Method == "GET" {
		h.Set("Content-Type", "text/html; charset=utf-8")
		w.tpl.Execute(out, w)
		return
	}
	if !w.Auth {
		if !same(w.ticket, r.PostForm.Get("ticket")) {
			http.Error(out, "invalid setup token", 403)
			return
		}
		w.ticket = ""
		w.cookie = rand.Text()
		http.SetCookie(out, &http.Cookie{Name: "station_setup", Value: w.cookie, Path: "/setup", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	} else {
		before := w.Modes()
		fields := append([][]Field{w.Fields}, w.Rows...)
		for i, row := range fields {
			for j := range row {
				if i > 0 && j == 0 && !r.PostForm.Has(fmt.Sprintf("v%d_0", i)) {
					row[j].Value = "false"
					continue
				}
				if i == 0 && !r.PostForm.Has(fmt.Sprintf("v0_%d", j)) {
					continue
				}
				row[j].Value = strings.TrimSpace(r.PostForm.Get(fmt.Sprintf("v%d_%d", i, j)))
			}
		}
		action := r.PostForm.Get("action")
		if r.PostForm.Has("mode-selection") {
			for _, m := range before {
				checked := r.PostForm.Has("mode-" + m.Label)
				if checked != (m.Value != "0") {
					for _, row := range w.Rows {
						if row[2].Value == m.Label {
							row[0].Value = strconv.FormatBool(checked)
						}
					}
				}
			}
		}
		w.Message = ""
		if n, err := strconv.Atoi(r.PostForm.Get("copies")); err == nil && n >= 1 && n <= 3 {
			w.Copies = n
		}
		w.Advanced = action == "pick" || action == "add" || strings.HasPrefix(action, "copy-") || strings.HasPrefix(action, "remove-")
		if w.Source() == "extio" {
			old := w.Fields[10].Value
			name := r.PostForm.Get("plugin")
			if strings.HasPrefix(action, "plugin-") {
				name = strings.TrimPrefix(action, "plugin-")
			}
			w.selectPlugin(name)
			if old != w.Fields[10].Value || action == "refresh" || strings.HasPrefix(action, "plugin-") {
				w.probePlugin(r.Context())
			} else {
				w.Gain = r.PostForm.Get("gain")
				w.AGC = r.PostForm.Get("agc")
			}
		}
		if strings.HasPrefix(action, "source-") {
			w.Switch(strings.TrimPrefix(action, "source-"))
		}
		switch action {
		case "band":
			for _, b := range bands() {
				if b.Band == r.PostForm.Get("band") {
					w.Band = b.Band
					w.Fields[5].Value = mhz(b.Input.Frequency)
					break
				}
			}
		case "modes":
			for _, row := range w.Rows {
				row[0].Value = strconv.FormatBool(r.PostForm.Has("mode-" + row[2].Value))
			}
			w.Message = "Mode choices updated. Preview settings before starting."
		case "test":
			w.Message = w.Form.test(r.Context())
		case "clear":
			w.Rows = nil
		case "pick":
			if len(w.Rows) < 128 && !w.choose(r.PostForm.Get("decoder")) {
				w.Message = "Select an installed decoder"
			}
		case "add":
			if len(w.Rows) < 128 {
				w.add()
			}
		case "preview", "save":
			c, err := w.build()
			c.CWCopies = w.Copies
			if err != nil {
				w.Message = err.Error()
			} else if action == "preview" {
				w.Message = coverageSummary(c)
			} else if err = Save(w.dir, c); err != nil {
				w.Message = err.Error()
			} else {
				w.saved = true
				http.Redirect(out, r, "/", 303)
				close(w.done)
				return
			}
		default:
			op, index, _ := strings.Cut(action, "-")
			j, err := strconv.Atoi(index)
			if err == nil && j >= 0 && j < len(w.Rows) {
				if op == "copy" && len(w.Rows) < 128 {
					w.Rows = append(w.Rows, append([]Field(nil), w.Rows[j]...))
				}
				if op == "remove" {
					w.Rows = append(w.Rows[:j], w.Rows[j+1:]...)
				}
			}
		}
	}
	http.Redirect(out, r, "/setup", 303)
}
func Web(ctx context.Context, dir, addr string) error {
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	host, _, _ := net.SplitHostPort(addr)
	if !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("first-run setup requires a loopback address or --wizard")
	}
	l, e := net.Listen("tcp", addr)
	if e != nil {
		return e
	}
	w := newWizard(dir)
	fmt.Fprintf(os.Stderr, "Setup http://%s/setup\nOne-time token %s\n", l.Addr(), w.ticket)
	srv := http.Server{Handler: w, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	select {
	case <-ctx.Done():
		srv.Close()
		return ctx.Err()
	case e := <-done:
		return e
	case <-w.done:
	}
	wait, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	if srv.Shutdown(wait) != nil {
		srv.Close()
	}
	<-done
	return nil
}
func (w *wizard) Installed(key string) bool {
	for _, c := range w.Choices {
		if c.Key == key {
			return true
		}
	}
	return false
}

func (w *wizard) Modes() []Field {
	var out []Field
	for _, mode := range []string{"CW", "FT8", "FT4", "WSPR", "SSTV"} {
		n, on := 0, 0
		for _, row := range w.Rows {
			if row[2].Value == mode {
				n++
				if row[0].Value == "true" {
					on++
				}
			}
		}
		if n > 0 {
			out = append(out, Field{mode, strconv.Itoa(on)})
		}
	}
	return out
}
