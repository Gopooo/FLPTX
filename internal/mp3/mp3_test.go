package mp3

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestWrite(t *testing.T) {
	for _, rate := range []int{44100, 48000, 96000} {
		d := make([]float32, 2*rate)
		for i := range d {
			d[i] = float32(.5 * math.Sin(2*math.Pi*440*float64(i/2)/float64(rate)))
		}
		p := filepath.Join(t.TempDir(), "a.mp3")
		if err := Write(p, rate, d, nil); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		if len(b) < 39000 || len(b) > 43500 { // one second at 320 kbps, and the last frames
			t.Fatal(rate, len(b))
		}
		at, n := 0, 0 // every frame starts where the one before ends
		for ; at+4 <= len(b); n++ {
			if b[at] != 0xff || b[at+1] != 0xfb || b[at+2]>>4 != 14 {
				t.Fatalf("%d Hz: no frame %d at %d", rate, n, at)
			}
			hz := []int{44100, 48000}[b[at+2]>>2&3]
			at += 144*320000/hz + int(b[at+2]>>1&1)
		}
		if at != len(b) {
			t.Fatal(rate, at, len(b))
		}
	}
	p := filepath.Join(t.TempDir(), "a.mp3")
	if Write(p, 22050, nil, nil) == nil {
		t.Fatal("22050 Hz")
	}
}
