package setup

import (
	"crypto/rand"
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"skimmaster/internal/config"
	"skimmaster/internal/router"
	"skimmaster/internal/schedule"
)

// Scheduler submits validated plans to the acquisition loop. Only controller
// methods may be called by HTTP handlers. Hardware stays on the rotation loop.
type Scheduler struct {
	Updates chan<- config.Config
	Current func() *schedule.Controller
}

type destination struct {
	original     config.Profile
	Name, Center string
}
type window struct {
	Target     int
	Start, End string
	Days       []string
}

func (w window) Checked(day string) bool {
	for _, d := range w.Days {
		if strings.EqualFold(day, d) {
			return true
		}
	}
	return false
}

var weekdays = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

type weeklyDraft struct {
	Paused                      bool
	saved                       config.Config
	Token, Message, Dwell, Cool string
	Profiles                    []destination
	Windows                     []window
	Ready                       bool
}

// Station edits mutate receiver and decoder structs in place. Keep the saved
// configuration isolated so unreviewed station edits cannot enter a plan.
func (d *weeklyDraft) setStation(c config.Config) {
	if c.Receiver != nil {
		rx := *c.Receiver
		c.Receiver = &rx
	}
	c.Decoders = slices.Clone(c.Decoders)
	d.saved = c
}

func newWeekly(c config.Config) weeklyDraft {
	d := weeklyDraft{Paused: c.SchedulePaused, Token: rand.Text(), Dwell: c.MinDwell.String(), Cool: c.Cooldown.String()}
	d.setStation(c)
	idx := map[string]int{}
	for i, p := range c.Profiles {
		center := ""
		if p.Frequency != nil {
			center = mhz(*p.Frequency)
		}
		d.Profiles = append(d.Profiles, destination{p, p.Name, center})
		idx[p.Name] = i
	}
	for _, r := range c.Schedule {
		days := r.Days
		if len(days) == 0 {
			days = weekdays
		}
		d.Windows = append(d.Windows, window{idx[r.Profile], r.Start, r.End, days})
	}
	return d
}

func (d *weeklyDraft) parse(v url.Values, action string) error {
	d.Paused = v.Has("paused")
	d.Dwell, d.Cool = v.Get("dwell"), v.Get("cool")
	for i := range d.Profiles {
		key := strconv.Itoa(i)
		d.Profiles[i].Name = strings.TrimSpace(v.Get("name" + key))
		d.Profiles[i].Center = strings.TrimSpace(v.Get("center" + key))
	}
	for i := range d.Windows {
		k := strconv.Itoa(i)
		n, e := strconv.Atoi(v.Get("target" + k))
		if e != nil || n < 0 || n >= len(d.Profiles) {
			return fmt.Errorf("Choose a profile for window %d", i+1)
		}
		d.Windows[i] = window{n, v.Get("start" + k), v.Get("end" + k), v["days"+k]}
	}
	switch action {
	case "profile":
		if len(d.Profiles) >= 64 {
			return fmt.Errorf("Maximum of 64 profiles")
		}
		dest := destination{Center: mhz(d.saved.Frequency)}
		for _, b := range bands() {
			if b.Band == v.Get("band") {
				dest.Name = b.Band
				dest.Center = mhz(b.Input.Frequency)
			}
		}
		d.Profiles = append(d.Profiles, dest)
	case "window":
		if len(d.Profiles) == 0 || len(d.Windows) >= 128 {
			return fmt.Errorf("Create a profile first. Maximum of 128 windows")
		}
		d.Windows = append(d.Windows, window{len(d.Profiles) - 1, "07:00", "18:00", weekdays})
	case "review":
	default:
		op, key, _ := strings.Cut(action, "-")
		i, e := strconv.Atoi(key)
		if e != nil || i < 0 {
			return fmt.Errorf("Invalid row")
		}
		switch {
		case op == "remove" && i < len(d.Windows):
			d.Windows = slices.Delete(d.Windows, i, i+1)
		case op == "delete" && i < len(d.Profiles):
			for _, w := range d.Windows {
				if w.Target == i {
					return fmt.Errorf("Remove or reassign windows using %q first", d.Profiles[i].Name)
				}
			}
			for j, w := range d.Windows {
				if w.Target > i {
					d.Windows[j].Target--
				}
			}
			d.Profiles = slices.Delete(d.Profiles, i, i+1)
		default:
			return fmt.Errorf("Invalid action")
		}
	}
	return nil
}

func (d *weeklyDraft) candidate() (config.Config, error) {
	c := d.saved
	c.SchedulePaused = d.Paused
	c.Schedule, c.Profiles = nil, nil
	for _, g := range []struct {
		label, val string
		dest       *config.Duration
	}{{"Minimum stay", d.Dwell, &c.MinDwell}, {"Return delay", d.Cool, &c.Cooldown}} {
		t, e := time.ParseDuration(strings.TrimSpace(g.val))
		if e != nil || t < 0 || t > 24*time.Hour {
			return c, fmt.Errorf("%s must be 0 to 24 hours. Try 5m or 0s.", g.label)
		}
		g.dest.Duration = t
	}
	for i, item := range d.Profiles {
		p := item.original
		p.Name = item.Name
		if p.Name == "" || len(p.Name) > 80 {
			return c, fmt.Errorf("Give profile %d a short name", i+1)
		}
		p.Frequency = nil
		if item.Center != "" {
			hz, e := Hertz(item.Center)
			if e != nil {
				return c, fmt.Errorf("Check the center for %s. Try 14.1 MHz", p.Name)
			}
			p.Frequency = &hz
			if c.Receiver != nil {
				rx := *c.Receiver
				rx.Frequency = hz
				if e := checkRadio(rx); e != nil {
					return c, fmt.Errorf("%s: %w", p.Name, e)
				}
			}
		}
		c.Profiles = append(c.Profiles, p)
	}
	for i, w := range d.Windows {
		if len(w.Days) == 0 || len(w.Days) > 7 {
			return c, fmt.Errorf("Select at least one start day for window %d", i+1)
		}
		c.Schedule = append(c.Schedule, schedule.Rule{Profile: c.Profiles[w.Target].Name, Start: w.Start, End: w.End, Days: w.Days})
	}
	return c, c.Validate()
}

func (d *weeklyDraft) submit(v url.Values, ctl Scheduler, path string) bool {
	d.Token = rand.Text()
	d.Message = ""
	action := v.Get("action")
	switch action {
	case "cancel":
		*d = newWeekly(d.saved)
	case "back":
		d.Ready = false
	case "pin", "resume":
		if ctl.Current == nil {
			return false
		}
		c := ctl.Current()
		if c == nil {
			d.Message = "Receiver is starting. Try again shortly."
			return false
		}
		if action == "resume" {
			c.Resume()
		} else if !c.Pin(v.Get("pin")) {
			d.Message = "Choose a saved profile."
			return false
		}
		d.Message = "Control updated. The receiver checks for changes every second."
	case "apply":
		if !d.Ready || cap(ctl.Updates) == 0 {
			d.Message = "Review the schedule before applying."
			return false
		}
		c, err := d.candidate()
		if err != nil {
			d.Ready = false
			d.Message = err.Error()
			return false
		}
		if err = save(filepath.Dir(path), filepath.Base(path), c); err != nil {
			d.Message = "Could not save the schedule. Check directory permissions."
			return false
		}
		ctl.Updates <- c
		*d = newWeekly(c)
		d.Message = "Schedule saved. Channels will reconnect on the next scheduler tick."
		return true
	default:
		d.Ready = false
		if e := d.parse(v, action); e != nil {
			d.Message = e.Error()
			return false
		}
		if action == "review" {
			if _, e := d.candidate(); e != nil {
				d.Message = e.Error()
				return false
			}
			d.Ready = true
		}
	}
	return false
}

//go:embed scheduler.html
var weeklyHTML string
var weeklyPage = template.Must(template.New("scheduler").Funcs(template.FuncMap{"bands": bands, "mhz": mhz, "weekdays": func() []string { return weekdays }}).Parse(weeklyHTML))

type weekView struct {
	*weeklyDraft
	Now, Active string
	Live        schedule.Decision
	Choices     []config.Profile
	Base        string
	Fixed       bool
	Preview     []string
}

func (v weekView) IsPaused() bool { return v.saved.SchedulePaused }
func (v weekView) Span(s string) string {
	hz, e := Hertz(s)
	if s == "" {
		hz = v.saved.Frequency
	} else if e != nil {
		return "Check center"
	}
	band := router.BandLabel(hz)
	if r := v.saved.Receiver; r != nil {
		return band + " · " + router.Capture(hz, r.Rate).MHzSpan() + " MHz"
	}
	return band
}
func (d *weeklyDraft) render(out io.Writer, ctl Scheduler) {
	now := time.Now().UTC()
	v := weekView{weeklyDraft: d, Now: now.Format("Mon 02 Jan 15:04:05 UTC"), Choices: d.saved.Profiles, Base: mhz(d.saved.Frequency)}
	if r := d.saved.Receiver; r != nil {
		v.Fixed = r.Device == "wav" || r.Mode == "external" && r.Control == ""
	}
	if ctl.Current != nil {
		if c := ctl.Current(); c != nil {
			v.Active, v.Live = c.Current(now)
		}
	}
	if d.Ready {
		c, e := d.candidate()
		if e == nil {
			plan, _ := c.Plan("")
			for at := now; len(v.Preview) < 8 && at.Before(now.AddDate(0, 0, 7)); {
				x := plan.At(at)
				target, _ := c.Target(x.Profile)
				v.Preview = append(v.Preview, fmt.Sprintf("%s   %s · %s", at.Format("Mon 02 Jan 15:04"), x.Profile, mhz(target.Frequency)))
				if x.Next.IsZero() {
					break
				}
				at = x.Next
			}
		}
	}
	weeklyPage.Execute(out, v)
}
