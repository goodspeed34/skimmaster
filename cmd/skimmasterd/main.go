package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"skimmaster/internal/config"
	"skimmaster/internal/spyclient"
	"sync"
	"syscall"
	"time"
)

func main() {
	path := flag.String("config", "config.json", "JSON configuration file")
	flag.Parse()
	cfg, err := config.Load(*path)
	if err != nil {
		log.Fatalf("%s: %v", *path, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client, err := spyclient.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	if err := run(ctx, client); err != nil {
		log.Fatal(err)
	}
}
func run(ctx context.Context, c *spyclient.Client) error {
	var wg sync.WaitGroup
	for _, ch := range []<-chan *spyclient.Frame{c.IQ(), c.AF(), c.FFT()} {
		wg.Go(func() {
			for frame := range ch {
				frame.Release()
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
			wg.Wait()
			log.Printf("final stats %+v", c.Stats())
			return err
		case <-ticker.C:
			log.Printf("stats %+v", c.Stats())
		}
	}
}
