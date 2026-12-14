package receiver

import "testing"

func TestControlPolicy(t *testing.T) {
	for _, url := range []string{"http://192.0.2.1:5556", "https://host/path", "http://user@127.0.0.1:5556"} {
		if _, e := New(url, "secret"); e == nil {
			t.Fatal(url)
		}
	}
	for _, url := range []string{"https://station.example:5556", "127.0.0.1:5556"} {
		if _, e := New(url, "secret"); e != nil {
			t.Fatal(e)
		}
	}
}
