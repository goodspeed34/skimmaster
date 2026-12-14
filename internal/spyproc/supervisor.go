package spyproc

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	mathrand "math/rand/v2"
	"os"
	"os/exec"
	"skimmaster/internal/config"
	"skimmaster/internal/process"
	"skimmaster/internal/receiver"
	"strings"
	"sync/atomic"
	"time"
)

type Instance struct {
	Client *receiver.Client
	PID    int
	ID     uint64
	Done   <-chan struct{}
}
type Supervisor struct {
	Current atomic.Pointer[Instance]
	Demand  atomic.Bool
	healthy atomic.Bool
}
type logs struct{ last time.Time }

func (l *logs) Write(b []byte) (int, error) {
	if time.Since(l.last) > time.Second {
		l.last = time.Now()
		log.Printf("easyspyserv %q", b[:min(512, len(b))])
	}
	return len(b), nil
}
func (s *Supervisor) Run(ctx context.Context, r config.Receiver) {
	delay := 250 * time.Millisecond
	for id := uint64(1); ctx.Err() == nil; id++ {
		s.healthy.Store(false)
		err := s.once(ctx, r, id)
		if ctx.Err() != nil {
			return
		}
		log.Printf("receiver %d stopped: %v", id, err)
		if s.healthy.Load() {
			delay = 250 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(30*time.Second, time.Duration(float64(delay)*(.8+.4*mathrand.Float64())))):
		}
		delay = min(30*time.Second, 2*delay)
	}
}
func (s *Supervisor) once(ctx context.Context, r config.Receiver, id uint64) error {
	token := rand.Text()
	api, e := receiver.New(r.Control, token)
	if e != nil {
		return e
	}
	args := []string{"--listen", r.Address, "--control-addr", r.Control, "--device", r.Device, "--freq", fmt.Sprint(r.Frequency), "--rate", fmt.Sprint(r.Rate), "--max-clients", fmt.Sprint(r.Max), "--parent-stdin"}
	if r.Device == "wav" {
		args = append(args, "--file", r.File, "--loop")
	}
	if r.Device == "extio" {
		args = append(args, "--dll", r.DLL, "--extio-host", r.Host)
	}
	if r.Upstream != "" {
		args = append(args, "--upstream", r.Upstream)
	}
	cmd := exec.Command(r.Command, args...)
	for _, env := range os.Environ() {
		key, _, _ := strings.Cut(env, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "SKIMMASTER_WEB_") && !strings.EqualFold(key, "EASYSPYSERV_CONTROL_TOKEN") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	cmd.Env = append(cmd.Env, "EASYSPYSERV_CONTROL_TOKEN="+token)
	cmd.Stdout = &logs{}
	cmd.Stderr = &logs{}
	cmd.WaitDelay = r.Grace.Duration
	stdin, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	defer stdin.Close()
	group, e := process.Start(cmd)
	if e != nil {
		return e
	}

	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	life := make(chan struct{})
	defer func() {
		s.Current.Store(nil)
		close(life)
		stdin.Close()
		select {
		case <-done:
			group.Kill()
		case <-time.After(r.Grace.Duration):
			group.Kill()
			<-done
		}
	}()
	clock := time.NewTicker(200 * time.Millisecond)
	defer clock.Stop()
	start, last := time.Now(), time.Now()
	var blocks uint64
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			return nil
		case <-clock.C:
			probe, stop := context.WithTimeout(ctx, time.Second)
			v, err := api.Request(probe, 0, 0)
			stop()
			if s.Current.Load() == nil {
				if err != nil {
					if time.Since(start) > r.Startup.Duration {
						return err
					}
					continue
				}
				s.Current.Store(&Instance{api, cmd.Process.Pid, id, life})
				last = time.Now()
				start = last
			}
			if err == nil && (!s.Demand.Load() || blocks != v.Blocks) {
				last = time.Now()
				blocks = v.Blocks
				if time.Since(start) >= 10*time.Second {
					s.healthy.Store(true)
				}
			}
			if time.Since(last) > r.Stall.Duration {
				return fmt.Errorf("capture stalled")
			}
		}
	}
}
