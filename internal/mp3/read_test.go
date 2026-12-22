package mp3

import (
	"math"
	"path/filepath"
	"testing"
)

// What Write writes, Read reads: the same sound, at the same level.
func TestRead(t *testing.T) {
	d := make([]float32, 2*48000)
	for i := range d {
		d[i] = float32(.5 * math.Sin(2*math.Pi*440*float64(i/2)/48000))
	}
	p := filepath.Join(t.TempDir(), "a.mp3")
	if err := Write(p, 48000, d, nil); err != nil {
		t.Fatal(err)
	}
	m, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if m.Rate != 48000 || m.Channels != 2 || m.First != 0 || m.Last != len(m.Data)/2 || m.Last < 48000 {
		t.Fatal(m.Rate, m.Channels, m.First, m.Last)
	}
	var top float32
	for _, v := range m.Data[20000:60000] {
		top = max(top, v)
	}
	if top < .49 || top > .51 {
		t.Fatal("level", top)
	}
	if _, err := firstFrame([]byte("not an mp3 at all")); err == nil {
		t.Fatal("read something else")
	}
}
