package worker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMockDecoder(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "decoder.exe")
	if b, err := exec.Command("go", "build", "-o", exe, "../../testdata/mockdecoder").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-chunk=2", "-delay=20ms")
	cmd.Stdin = strings.NewReader("abcde")
	var logs bytes.Buffer
	cmd.Stderr = &logs
	start := time.Now()
	out, err := cmd.Output()
	if err != nil || time.Since(start) < 55*time.Millisecond || strings.Count(logs.String(), "decoder debug") != 3 {
		t.Fatalf("%v logs %s", err, &logs)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("%q", out)
	}
	for i, kind := range []string{"spot", "status", "noise"} {
		var e struct {
			Type              string
			Seq, Bytes, First int
		}
		if json.Unmarshal([]byte(lines[i]), &e) != nil || e.Type != kind || e.Seq != i || e.Bytes != min(2, 5-i*2) || e.First != 'a'+2*i {
			t.Fatal(lines[i])
		}
	}
	cmd = exec.CommandContext(ctx, exe, "-chunk=1", "-stall-after=1")
	cmd.Stdin = strings.NewReader("ab")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	scan := bufio.NewScanner(pipe)
	stalled := scan.Scan() && scan.Scan() && scan.Text() == "stalled"
	cmd.Process.Kill()
	cmd.Wait()
	if !stalled || ctx.Err() != nil || bytes.Count(stdout.Bytes(), []byte("\n")) != 1 {
		t.Fatalf("stall failed: %q", stdout.Bytes())
	}
}
