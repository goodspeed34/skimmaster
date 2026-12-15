package setup

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

func wavRate(path string) (uint32, error) {
	f, e := os.Open(path)
	if e != nil {
		return 0, e
	}
	defer f.Close()
	var h [12]byte
	bad := fmt.Errorf("expected a WAV or RF64 IQ recording with a sample rate")
	if _, e = io.ReadFull(f, h[:]); e != nil || string(h[8:]) != "WAVE" || string(h[:4]) != "RIFF" && string(h[:4]) != "RF64" {
		return 0, bad
	}
	for range 128 {
		if _, e = io.ReadFull(f, h[:8]); e != nil {
			break
		}
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		if string(h[:4]) == "fmt " && n >= 16 {
			if _, e = io.ReadFull(f, h[:8]); e != nil {
				break
			}
			return binary.LittleEndian.Uint32(h[4:]), nil
		}
		if _, e = f.Seek(n+n%2, io.SeekCurrent); e != nil {
			break
		}
	}
	return 0, bad
}
