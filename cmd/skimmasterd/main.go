package main

import (
	"context"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"skimmaster/internal/config"
	"skimmaster/internal/router"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/webui"
	"skimmaster/internal/worker"
)

func main() {
	path := flag.String("config", "config.json", "JSON configuration file")
	addr := flag.String("web-addr", "", "override console IP:port (empty disables)")
	flag.Parse()
	cfg, err := config.Load(*path)
	if err != nil {
		log.Fatalf("%s: %v", *path, err)
	}
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "web-addr" {
			cfg.WebAddr = *addr
		}
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client, err := spyclient.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	m := worker.New(cfg, log.Default())
	acquire := func(parent context.Context) error { return serve(parent, client, m, os.Stdout) }
	if cfg.WebAddr == "" {
		err = acquire(ctx)
	} else {
		var ui *webui.Server
		ui, err = webui.New(cfg)
		if err == nil {
			err = ui.Run(ctx, client, m, acquire)
		}
	}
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
