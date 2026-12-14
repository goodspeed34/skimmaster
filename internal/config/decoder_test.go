package config

import (
	"os"
	"testing"
	"time"
)

func TestDecoderConfig(t *testing.T) {
	c, e := Load("../../config.mock.json")
	if e != nil || len(c.Decoders) != 3 || c.Decoders[0].QueueCapacity != 16 || c.Decoders[0].WriteTimeout.Duration != 10*time.Second {
		t.Fatal(c, e)
	}
	path := t.TempDir() + "/test.json"
	for _, v := range []string{`"mode":"bad"`, `"queue_capacity":0`, `"write_timeout":"0s"`, `"bogus":0`, `"enabled":true`, `"command":""`, `"id":"x"},{"id":"x","mode":"CW","command":"x"`} {
		data := `{"streams":["AF"],"decoders":[{"id":"x","command":"x","mode":"CW",` + v + `}]}`
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatal(data)
		}
	}
	c.Streams = []string{"AF"}
	c.Decoders[0].Enabled = false
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
}
