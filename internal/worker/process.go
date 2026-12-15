package worker

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"skimmaster/internal/router"
)

var nextSession atomic.Uint64

func (w *Worker) run(ctx context.Context) {
	defer func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.closed = true
		w.flush()
		w.state = "stopped"
		w.id = 0
		w.pid = 0
	}()
	delay := w.manager.initial
	var generation uint64
	for ctx.Err() == nil {
		w.mu.Lock()
		src, changed, q := w.src, w.changed, w.queue
		if !live(src) {
			w.flush()
			w.state = "stopped"
			w.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-changed:
				continue
			}
		}
		w.state = "starting"
		w.mu.Unlock()
		if generation != src.Generation {
			generation = src.Generation
			delay = w.manager.initial
		}
		start := time.Now()
		err := w.child(ctx, src, changed, q)
		if ctx.Err() != nil {
			return
		}
		w.mu.Lock()
		if w.changed != changed || w.src.Generation != generation || !live(src) {
			w.mu.Unlock()
			continue
		}
		w.flush()
		w.state = "backoff"
		w.mu.Unlock()
		if time.Since(start) >= 10*time.Second {
			delay = w.manager.initial
		}
		pause := min(30*time.Second, time.Duration(float64(delay)*(.8+.4*rand.Float64())))
		delay = min(30*time.Second, delay*2)
		w.manager.log.Printf("decoder=%q exit=%v retry=%s", w.cfg.ID, err, pause)
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-src.Done:
		case <-time.After(pause):
		}
	}
}

// Each attempt owns its pipes, watchdog and completion channels. Wait is
// called once. os/exec pumps stdout/stderr concurrently into bounded readers.
func (w *Worker) child(ctx context.Context, src router.Source, changed <-chan struct{}, q <-chan []byte) error {
	cmd := exec.Command(w.cfg.Command, w.cfg.Args...)
	for _, env := range os.Environ() {
		key, _, _ := strings.Cut(env, "=")
		if !strings.EqualFold(key, "EASYSPYSERV_CONTROL_TOKEN") && !strings.EqualFold(key, "SKIMMASTER_WEB_USER") && !strings.EqualFold(key, "SKIMMASTER_WEB_PASSWORD") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, out := io.Pipe()
	stderr, logs := io.Pipe()
	cmd.Stdout = out
	cmd.Stderr = logs
	cmd.WaitDelay = w.manager.grace
	group, err := startGroup(cmd)
	if err != nil {
		stdin.Close()
		out.Close()
		logs.Close()
		return err
	}
	s := session{w, src, nextSession.Add(1), cmd.Process.Pid}
	w.mu.Lock()
	w.starts.Add(1)
	if w.changed == changed && w.src.Generation == src.Generation && live(src) {
		w.lastError = ""
		w.id = s.id
		w.pid = s.pid
		w.state = "running"
	}
	w.mu.Unlock()

	var wg sync.WaitGroup
	wg.Go(func() { defer stdout.Close(); s.read(stdout, false) })
	wg.Go(func() { defer stderr.Close(); s.read(stderr, true) })
	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		out.Close()
		logs.Close()
		exited <- err
	}()
	stop := make(chan struct{})
	failure := make(chan error, 1)
	wg.Go(func() { defer stdin.Close(); s.feed(stdin, q, stop, failure) })

	var done, force bool
	select {
	case err = <-exited:
		done = true
	case err = <-failure:
		force = true
	case <-ctx.Done():
	case <-changed:
		force = true
	case <-src.Done:
		force = ctx.Err() == nil
	}
	w.mu.Lock()
	w.id = 0
	w.state = "stopping"
	if w.changed == changed && w.src.Generation == src.Generation {
		w.flush()
	}
	w.mu.Unlock()
	close(stop)
	if !done {
		if group.terminate(force) {
			select {
			case err = <-exited:
				done = true
			case <-time.After(w.manager.grace):
			}
		}
	}
	group.kill()
	if !done {
		<-exited
	}
	wg.Wait()
	w.mu.Lock()
	w.exits.Add(1)
	w.pid = 0
	w.mu.Unlock()
	return err
}

// Each timer competes with exactly one write completion. The callback can
// signal only its own supervisor. It never closes a pipe or kills a process.
func (s session) feed(stdin io.Writer, q <-chan []byte, stop <-chan struct{}, failure chan<- error) {
	w := s.w
	for {
		select {
		case <-stop:
			return
		case b := <-q:
			w.mu.Lock()
			current := w.id == s.id && live(s.src)
			w.mu.Unlock()
			if !current {
				w.free <- b
				w.dropped.Add(1)
				return
			}
			var finished atomic.Bool
			callbackDone := make(chan struct{})
			timer := time.AfterFunc(w.cfg.WriteTimeout.Duration, func() {
				defer close(callbackDone)
				if finished.CompareAndSwap(false, true) {
					select {
					case <-stop:
						return
					default:
					}
					w.timeouts.Add(1)
					failure <- fmt.Errorf("stdin write timeout for session %d", s.id)
				}
			})
			n, err := stdin.Write(b)
			completed := finished.CompareAndSwap(false, true)
			if !timer.Stop() {
				<-callbackDone
			}
			w.writtenBytes.Add(uint64(n))
			if n != len(b) && err == nil {
				err = io.ErrShortWrite
			}
			w.free <- b
			if err != nil || !completed {
				w.dropped.Add(1)
				if completed {
					failure <- err
				}
				return
			}
			w.written.Add(1)
		}
	}
}
