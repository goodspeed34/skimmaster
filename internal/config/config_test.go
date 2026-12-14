package config

import (
	"os"
	"reflect"
	"testing"
)

func TestLoad(t *testing.T) {
	path := t.TempDir() + "/config.json"
	for _, s := range []string{"{}", `{"unknown":true}`, `{"address":"bad"}`, `{"address":"localhost:65536"}`, `{"streams":[]}`, `{"streams":["IQ","IQ"]}`, `{"af_rate":500}`, `{"iq_format":"bad"}`, `{"sideband":"bad"}`, `{"fft_queue":0}`, `{"af_queue":257}`, `{"connect_timeout":"0s"}`, `{"max_delay":"1ms"}`, "{}{}", "null", "{"} {
		if e := os.WriteFile(path, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
		c, e := Load(path)
		if (s == "{}") != (e == nil) || e == nil && !reflect.DeepEqual(c, Default()) {
			t.Fatal(s, c, e)
		}
	}
	if c, e := Load("../../config.json"); e != nil || !reflect.DeepEqual(c, Default()) {
		t.Fatal(c, e)
	}
}
