//go:build realdecoders

package worker

import (
	"encoding/binary"
	"encoding/xml"
	"io"
	"math"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// Offline only. Decode SDR Console auxi metadata rather than using wall time.
func TestRecordingUTC(t *testing.T) {
	path := os.Getenv("SKIM_TEST_RECORDING")
	if path == "" {
		t.Skip("set SKIM_TEST_RECORDING for 15 m playback")
	}
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	var h [12]byte
	read := func(b []byte) {
		if _, e := io.ReadFull(f, b); e != nil {
			t.Fatal(e)
		}
	}
	read(h[:])
	if string(h[:4]) != "RF64" || string(h[8:]) != "WAVE" {
		t.Fatal("expected RF64 WAVE")
	}
	var start time.Time
	valid := false
	for {
		read(h[:8])
		if string(h[:4]) == "data" {
			break
		}
		size := binary.LittleEndian.Uint32(h[4:])
		if size > 1<<20 {
			t.Fatal("header too large")
		}
		chunk := make([]byte, size+size%2)
		read(chunk)
		switch string(h[:4]) {
		case "fmt ":
			valid = len(chunk) >= 16 && binary.LittleEndian.Uint32(chunk) == 0x20001 && binary.LittleEndian.Uint32(chunk[4:]) == 96000 && binary.LittleEndian.Uint16(chunk[14:]) == 16
		case "auxi":
			u := make([]uint16, len(chunk)/2)
			for j := range u {
				u[j] = binary.LittleEndian.Uint16(chunk[2*j:])
			}
			var info struct {
				Definition struct {
					Center  int    `xml:"RadioCenterFreq,attr"`
					Seconds int64  `xml:"UTCSeconds,attr"`
					File    string `xml:"Filename,attr"`
				}
			}
			if e := xml.Unmarshal([]byte(strings.TrimRight(string(utf16.Decode(u)), "\x00")), &info); e != nil {
				t.Fatal(e)
			}
			d := info.Definition
			parts := strings.Fields(d.File)
			if d.Center != 21038400 || len(parts) < 2 {
				t.Fatal("expected 21.038400 MHz recording")
			}
			start, e = time.Parse("02-Jan-2006 150405.000", strings.Join(parts[:2], " "))
			if e != nil || start.Unix() != d.Seconds {
				t.Fatal("inconsistent UTC", start, d.Seconds)
			}
		}
	}
	if start.IsZero() || !valid {
		t.Fatal("missing timestamp or wrong sample format")
	}
	iq := make([]byte, 96*96000*4)
	read(iq)
	stamp := start.Format(time.RFC3339Nano)
	t.Log("capture", stamp)
	for _, v := range []struct {
		mode   string
		offset int
	}{{"FT8", 35600}, {"FT4", 41600}, {"CW96", 0}} {
		data := iq
		if v.offset != 0 {
			data = usb(iq, v.offset)
		}
		spots := native(t, v.mode, data, stamp)
		t.Log(v.mode, len(spots), "spots")
		if v.mode == "CW96" {
			found := false
			for _, r := range spots {
				if r.Callsign == "OK2PVF" && math.Abs(float64(*r.Offset+27328)) < 30 {
					found = true
				}
			}
			if !found {
				t.Error("missing OK2PVF")
			}
		}
		if v.mode == "FT8" {
			for call, hz := range map[string]int64{"UA0SR": 953, "DL9HK": 516} {
				found := false
				for _, r := range spots {
					if r.Callsign == call && math.Abs(float64(*r.Offset-hz)) <= 10 {
						found = true
					}
				}
				if !found {
					t.Errorf("missing %s near %d Hz", call, hz)
				}
			}
		}
	}
}

// Translation and centered FIR decimation by eight for the recording test.
// Selecting the positive audio band before taking the real part rejects LSB.
func usb(iq []byte, offset int) []byte {
	const taps = 193
	var kernel [taps]complex128
	osc := func(hz, j int) complex128 {
		s, c := math.Sincos(2 * math.Pi * float64(hz*j) / 96000)
		return complex(c, s)
	}
	for k := range kernel {
		j := k - taps/2
		x := math.Pi * float64(j)
		v := 3200. / 96000
		if j != 0 {
			v = math.Sin(x*v) / x
		}
		kernel[k] = complex(v*(.54+.46*math.Cos(x/96)), 0) * osc(-(offset+1800), j)
	}
	buf := make([]complex128, 96000+taps)
	pcm := make([]byte, len(iq)/16)
	for base := 0; base < len(iq)/4; base += 96000 {
		for k := range buf {
			j := base + k - taps/2
			buf[k] = 0
			if j >= 0 && j < len(iq)/4 {
				b := iq[j*4:]
				buf[k] = complex(float64(int16(binary.LittleEndian.Uint16(b))), float64(int16(binary.LittleEndian.Uint16(b[2:]))))
			}
		}
		for k := 0; k < 96000; k += 8 {
			var z complex128
			for j, c := range kernel {
				z += c * buf[k+j]
			}
			a := real(z * osc(-offset, k))
			binary.LittleEndian.PutUint16(pcm[(base+k)/4:], uint16(int16(min(32767, max(-32768, a)))))
		}
	}
	return pcm
}
