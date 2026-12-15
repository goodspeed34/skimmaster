package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"skimmaster/internal/bundle"
	"skimmaster/internal/setup"
	"skimmaster/internal/sinks"
	"skimmaster/internal/tray"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"skimmaster/internal/config"
	"skimmaster/internal/receiver"
	"skimmaster/internal/router"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/webui"
	"skimmaster/internal/worker"
)

func main() {
	var dir string
	for _, name := range []string{"dir", "config-dir", "state-dir"} {
		flag.StringVar(&dir, name, "", "station directory")
	}
	wizard := flag.Bool("wizard", false, "interactive station setup")
	path := flag.String("config", "config.json", "JSON configuration file")
	addr := flag.String("web-addr", "", "override console IP:port (empty disables)")
	showTray := flag.Bool("tray", false, "Windows notification icon")
	manual := flag.String("profile", "", "pin one receiver profile or base")
	check := flag.Bool("check", false, "validate configuration and inspect schedule without binding")
	when := flag.String("at", "", "RFC3339 schedule preview time")
	resume := flag.Bool("resume-schedule", false, "clear running loopback daemon override")
	diag := flag.Bool("diag", false, "query running loopback daemon health")
	list := flag.Bool("list-decoders", false, "inspect local decoder files")
	verify := flag.Bool("verify-decoders", false, "probe local adapter capabilities")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	online := !(*check || *when != "" || *diag || *resume)
	explicit := false
	flags := 0
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "config":
			explicit = true
		case "dir", "config-dir", "state-dir":
			flags++
		}
	})
	if *list || *verify {
		items, err := bundle.Inventory(dir, *verify)
		json.NewEncoder(os.Stdout).Encode(items)
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if flags > 1 || flags > 0 && (explicit || dir == "") || *wizard && (dir == "" || !online) {
		log.Fatal("use one directory flag or --config. --wizard requires a directory and normal startup")
	}
	if dir != "" {
		var err error
		dir, err = filepath.Abs(dir)
		if err != nil {
			log.Fatal(err)
		}
		*path = filepath.Join(dir, "config.json")
		if online {
			lock, e := setup.Lock(dir)
			if e != nil {
				log.Fatal(e)
			}
			defer lock.Close()
			_, e = os.Lstat(*path)
			if *wizard {
				e = setup.CLI(dir, os.Stdin, os.Stderr)
			} else if errors.Is(e, os.ErrNotExist) {
				e = setup.Web(ctx, dir, *addr)
			}
			if e != nil {
				log.Fatal(e)
			}
		}
	}
	cfg, err := config.Load(*path)
	if err != nil {
		log.Fatalf("%s: %v", *path, err)
	}
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "web-addr" {
			cfg.WebAddr = *addr
		}
	})
	if dir != "" {
		setup.Resolve(dir, &cfg)
	}
	if !*diag && !*resume {
		if err := bundle.Configure(&cfg); err != nil {
			log.Fatal(err)
		}
	}
	if r := cfg.Receiver; r != nil && r.Mode == "external" && r.Control != "" {
		if _, err := receiver.New(r.Control, os.Getenv("EASYSPYSERV_CONTROL_TOKEN")); err != nil {
			log.Fatal(err)
		}
	}
	plan, err := cfg.Plan(*manual)
	if err != nil {
		log.Fatal(err)
	}
	var active atomic.Pointer[spyclient.Client]
	var ui *webui.Server
	if cfg.WebAddr != "" {
		ui, err = webui.New(cfg)
		if err != nil {
			log.Fatal(err)
		}
	}
	if *check || *when != "" {
		if err := inspect(cfg, plan, *when); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *resume {
		if err := controlRequest(cfg, true); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *diag {
		if err := liveDiag(cfg); err != nil {
			log.Fatal(err)
		}
		return
	}
	if dir != "" {
		if err := setup.State(dir, "running"); err != nil {
			log.Fatal(err)
		}
		defer func() {
			if e := setup.State(dir, "stopped"); e != nil {
				log.Print(e)
			}
		}()
	}
	reporters, e := sinks.New(cfg.Sinks)
	if e != nil {
		log.Fatal(e)
	}

	reporting, end := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { reporters.Run(reporting); close(done) }()
	acquire := func(parent context.Context) error {
		var output io.Writer = os.Stdout
		if *showTray {
			url := ""
			if ui != nil {
				host, _, _ := net.SplitHostPort(ui.Addr())
				if net.ParseIP(host).IsLoopback() {
					url = "http://" + ui.Addr()
				}
			}
			e := tray.Start(parent, url, func() string {
				client := active.Load()
				if client == nil {
					return "Switching profile"
				}
				return fmt.Sprintf("Spy Server %s\n%+v", client.State(), client.Stats())
			}, stop)
			if e != nil {
				return e
			}
			if _, e := os.Stdout.Stat(); e != nil {
				output = io.Discard
			}
		}
		return scheduled(parent, cfg, plan, ui, reporters, &active, output)
	}
	if cfg.WebAddr == "" {
		err = acquire(ctx)
	} else {
		err = ui.Listen(ctx, acquire)
	}
	end()
	<-done
	if err != nil {
		log.Fatal(err)
	}
}

// run starts acquisition without external decoders.
func run(ctx context.Context, c *spyclient.Client) error {
	return serve(ctx, c, worker.New(config.Default(), log.Default()), io.Discard)
}

func serve(parent context.Context, c *spyclient.Client, m *worker.Manager, out io.Writer) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() { m.Run(ctx) })
	output := make(chan error, 1)
	go func() {
		err := m.WriteEvents(out)
		if err != nil {
			cancel()
		}
		output <- err
	}()
	for stream, ch := range map[string]<-chan *spyclient.Frame{"IQ": c.IQ(), "AF": c.AF(), "FFT": c.FFT()} {
		wg.Go(func() {
			for f := range ch {
				if src := c.Connection(); src != nil && src.Generation == f.Generation && ctx.Err() == nil {
					m.Routes.Dispatch(stream, router.Source{Generation: f.Generation, Done: src.Done}, f.Payload)
				}
				f.Release()
			}
		})
	}
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			cancel()
			wg.Wait()
			log.Printf("final stats %+v", c.Stats())
			select {
			case outputErr := <-output:
				if outputErr != nil {
					return outputErr
				}
			case <-time.After(2 * time.Second):
				return context.DeadlineExceeded
			}
			return err
		case <-ticker.C:
			log.Printf("stats %+v", c.Stats())
			for _, w := range m.Workers {
				log.Printf("worker %+v", w.Stats())
			}
		}
	}
}
