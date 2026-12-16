package webui

import (
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"skimmaster/internal/config"
	"skimmaster/internal/schedule"
	"strings"
	"sync/atomic"
	"time"
)

type atomicControl = atomic.Pointer[schedule.Controller]

func (s *Server) Scheduler() *schedule.Controller { return s.control.Load() }
func (s *Server) Control(c *schedule.Controller)  { s.control.Store(c) }
func (s *Server) Progress(d schedule.Decision) {
	x := s.state
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.profile.Profile == d.Profile {
		x.profile = d
	}
}
func Readiness(c config.Config) string {
	if c.WebAddr == "" {
		return "disabled"
	}
	return fmt.Sprintf("%s validated, port untested, auth=%t", c.WebAddr, c.WebAuth)
}
func Limits(c config.Config) string {
	return fmt.Sprintf("IQ/AF/FFT %d/%d/%d frames · %d spots · %d bytes · %d exports · %d query bytes", c.IQQueue, c.AFQueue, c.FFTQueue, MaxRecords, MaxBytes, MaxExports, MaxQuery)
}
func (s *Server) scheduleAction(w http.ResponseWriter, r *http.Request) {
	c := s.control.Load()
	if c == nil {
		http.Error(w, "unavailable", 503)
		return
	}
	deny := func() { http.Error(w, "forbidden", 403) }
	host, _, _ := net.SplitHostPort(r.Host)
	remote, _, _ := net.SplitHostPort(r.RemoteAddr)
	local, _, _ := net.SplitHostPort(s.Addr())
	if net.ParseIP(local).IsLoopback() && !net.ParseIP(host).IsLoopback() && host != "localhost" {
		deny()
		return
	}
	cli := r.Header.Get("X-SkimMaster-CLI") == "1" && r.Header.Get("Origin") == "" && net.ParseIP(remote).IsLoopback() && net.ParseIP(host).IsLoopback() && net.ParseIP(local).IsLoopback()
	if r.Method == "GET" {
		if !cli {
			deny()
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, s.token)
		return
	}
	token := r.Header.Get("X-CSRF-Token")
	if cli {
		if r.ContentLength != 0 {
			deny()
			return
		}
	} else {
		origin, e := url.Parse(r.Header.Get("Origin"))
		if e != nil || !strings.EqualFold(origin.Host, r.Host) || origin.Scheme != "https" && (origin.Scheme != "http" || r.TLS != nil || !net.ParseIP(local).IsLoopback()) {
			deny()
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil {
			deny()
			return
		}
		token = r.PostForm.Get("csrf")
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) != 1 {
		deny()
		return
	}
	c.Resume()
	d := c.At(time.Now())
	s.state.mu.Lock()
	if s.state.profile.Override != "" {
		d.Profile = s.state.profile.Profile
		s.state.profile = d
	}
	s.state.mu.Unlock()
	s.broker.Publish(message("status", s.state.Snapshot().Status))
	if cli {
		w.WriteHeader(204)
		return
	}
	http.Redirect(w, r, "/config", 303)
}
