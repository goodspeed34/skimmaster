package setup

import (
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"skimmaster/internal/config"
	"skimmaster/internal/schedule"
)

func TestWeeklyEditor(t *testing.T) {
	dir := t.TempDir()
	c := config.Default()
	rx := config.DefaultReceiver()
	rx.Command = "private-receiver"
	c.Receiver = &rx
	if err := Save(dir, c); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	p, _ := c.Plan("")
	ctl := schedule.NewController(p, 0, 0)
	ctl.Activate(time.Now())
	plans := make(chan config.Config, 1)
	station := make(chan config.Config, 1)
	h, e := Editor(path, dir, station, Scheduler{plans, func() *schedule.Controller { return ctl }})
	if e != nil {
		t.Fatal(e)
	}
	const origin = "http://127.0.0.1:8080"
	req := func(route string, v url.Values, code int) string {
		t.Helper()
		method := "GET"
		if v != nil {
			method = "POST"
		}
		r := httptest.NewRequest(method, origin+route, strings.NewReader(v.Encode()))
		r.RemoteAddr = "127.0.0.1:40000"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		html := w.Body.String()
		if w.Code != code || code == 303 && w.Header().Get("Location") != route || code == 200 && !strings.Contains(html, "</html>") || strings.Contains(html, "private-receiver") {
			t.Fatalf("%d %s", w.Code, html)
		}
		return html
	}
	token := func(route string) string {
		return regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(req(route, nil, 200))[1]
	}
	// A station draft must never leak into a schedule save.
	req("/settings", url.Values{"action": {"review"}, "csrf": {token("/settings")}, "center": {"21 MHz"}, "rate": {"1 MS/s"}, "copies": {"2"}}, 303)
	stale := token("/settings")
	const route = "/scheduler"
	v := url.Values{"dwell": {"5m"}, "cool": {"10m"}, "band": {"40m"}}
	post := func(action string) string {
		v.Set("action", action)
		v.Set("csrf", token(route))
		req(route, v, 303)
		return req(route, nil, 200)
	}
	if !strings.Contains(post("profile"), "7.035000 MHz") {
		t.Fatal("profile missing")
	}
	req(route, v, 409)
	v.Set("name0", "Evening")
	v.Set("center0", "7.1 MHz")
	post("window")
	v.Set("target0", "0")
	v.Set("start0", "20:00")
	v.Set("end0", "05:00")
	if !strings.Contains(post("review"), "at least one") {
		t.Fatal("no start day")
	}
	v["days0"] = []string{"Fri", "Sat"}
	if !strings.Contains(post("review"), "Apply schedule") || len(plans) != 0 {
		t.Fatal("preview")
	}
	if !strings.Contains(post("apply"), "Schedule saved") || len(station) != 0 || len(plans) != 1 {
		t.Fatal("apply")
	}
	req("/settings", url.Values{"action": {"apply"}, "csrf": {stale}}, 409)
	next := <-plans
	saved, err := config.Load(path)
	if err != nil || saved.Frequency != rx.Frequency || saved.Receiver.Command != rx.Command || saved.MinDwell.Duration != 5*time.Minute || saved.Cooldown.Duration != 10*time.Minute || len(saved.Schedule) != 1 {
		t.Fatal(saved, err)
	}
	plan, err := next.Plan("")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 12, 4, 59, 0, 0, time.UTC)
	if plan.At(at).Profile != "Evening" || plan.At(at.Add(time.Minute)).Profile != "base" {
		t.Fatal("overnight")
	}
	ctl.Replace(plan, 0, 0)
	v.Set("pin", "Evening")
	if !strings.Contains(post("pin"), "Resume schedule") || ctl.At(at).Override != "Evening" {
		t.Fatal("hold")
	}
	post("resume")
	if ctl.At(at).Override != "" {
		t.Fatal("resume")
	}
	v.Set("paused", "on")
	post("review")
	post("apply")
	if len(plans) != 1 {
		t.Fatal("pause not saved")
	}
	paused := <-plans
	plan, err = paused.Plan("")
	if err != nil || plan.At(at).Profile != "base" || len(paused.Schedule) != 1 {
		t.Fatal("pause")
	}
	paused.Schedule = append(paused.Schedule, paused.Schedule[0])
	if paused.Validate() == nil {
		t.Fatal("paused overlap accepted")
	}
}

func TestScheduleRows(t *testing.T) {
	d := newWeekly(config.Default())
	d.Profiles = []destination{{Name: "A"}, {Name: "B"}}
	d.Windows = []window{{Target: 1}}
	v := url.Values{"target0": {"1"}, "name0": {"A"}, "name1": {"B"}}
	if d.parse(v, "delete-1") == nil {
		t.Fatal("deleted referenced profile")
	}
	if e := d.parse(v, "delete-0"); e != nil || d.Windows[0].Target != 0 || d.Profiles[0].Name != "B" {
		t.Fatal("reindex", e)
	}
}
