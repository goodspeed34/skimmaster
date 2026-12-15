package spyproc

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestStartupTail(t *testing.T) {
	d := diagnostic{secret: "private"}
	d.Write([]byte(strings.Repeat("界", 3000)))
	d.Write([]byte("private USB busy"))
	if len(d.tail) > 2048 || !utf8.ValidString(d.text()) || strings.Contains(d.text(), d.secret) || !strings.HasSuffix(d.text(), "USB busy") {
		t.Fatal("bad stderr tail")
	}
}
