package spyproc

import (
	"context"
	"net"
	"net/http"
	"os"
	"skimmaster/internal/config"
	"testing"
	"time"
)

// A controllable child accepts the real launch flags but never advances capture.
func TestMain(m *testing.M) {
	if os.Getenv("SKIM_TEST_CHILD") == "stall" && len(os.Args) > 4 && os.Args[1] == "--listen" {
		http.ListenAndServe(os.Args[4], http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/exit" {
				os.Exit(3)
			}
			w.Write([]byte(`{"state":"ready","frequency_hz":14100000,"sample_rate":1000000,"generation":1,"blocks":10}`))
		}))
		os.Exit(2)
	}
	os.Exit(m.Run())
}
func TestRecovery(t *testing.T) {
	t.Setenv("SKIM_TEST_CHILD", "stall")
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	r := config.DefaultReceiver()
	r.Control = ln.Addr().String()
	ln.Close()
	r.Command = os.Args[0]
	r.Stall.Duration = 500 * time.Millisecond
	r.Grace.Duration = 100 * time.Millisecond
	var sup Supervisor
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	stopped := make(chan struct{})
	go func() { sup.Run(ctx, r); close(stopped) }()
	defer func() {
		cancel()
		<-stopped
		if sup.Current.Load() != nil {
			t.Fatal("unreaped")
		}
	}()
	wait := func(id uint64) *Instance {
		for ctx.Err() == nil {
			if inst := sup.Current.Load(); inst != nil && inst.ID >= id {
				return inst
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("startup timeout")
		return nil
	}
	a := wait(1)
	select {
	case <-a.Done:
		t.Fatal("idle watchdog")
	case <-time.After(700 * time.Millisecond):
	}
	sup.Demand.Store(true)
	b := wait(2)
	sup.Demand.Store(false)
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+r.Control+"/exit", nil)
	if resp, _ := http.DefaultClient.Do(req); resp != nil {
		resp.Body.Close()
	}
	c := wait(3)
	if a.ID == b.ID || b.ID == c.ID {
		t.Fatal("reused instance")
	}
}
