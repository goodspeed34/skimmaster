// Command mockdecoder emits one deterministic event per chunk, including a short final chunk.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"
)

func main() {
	size := flag.Int("chunk", 1024, "bytes per event (1 to 1048576)")
	delay := flag.Duration("delay", 0, "pause before each read")
	stall := flag.Int("stall-after", -1, "stop reading after N chunks until killed (-1 disables)")
	flag.Parse()
	if *size < 1 || *size > 1<<20 || *delay < 0 || *stall < -1 {
		flag.Usage()
		os.Exit(2)
	}
	buf := make([]byte, *size)
	out := json.NewEncoder(os.Stdout)
	for i := 0; ; i++ {
		if i == *stall {
			fmt.Fprintln(os.Stderr, "stalled")
			for {
				time.Sleep(time.Hour)
			}
		}
		time.Sleep(*delay)
		n, err := io.ReadFull(os.Stdin, buf)
		if err == io.EOF {
			return
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "decoder debug: chunk=%d bytes=%d\n", i, n)
		event := map[string]any{"type": [3]string{"spot", "status", "noise"}[i%3], "seq": i, "bytes": n, "first": buf[0]}
		switch i % 3 {
		case 0:
			event["callsign"] = "K1ABC"
			event["offset_hz"] = 700
		case 1:
			event["message"] = "running"
		case 2:
			event["db"] = -95
		}
		if err := out.Encode(event); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err == io.ErrUnexpectedEOF {
			return
		}
	}
}
