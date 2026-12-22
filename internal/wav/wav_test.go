package wav

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.wav")
	in := []float32{0, 0.5, -0.25, 1.5, -1, 0.125}
	if err := WriteFloat(p, 48000, 2, in); err != nil {
		t.Fatal(err)
	}
	s, err := Read(p)
	if err != nil || s.Rate != 48000 || s.Channels != 2 || s.Frames() != 3 {
		t.Fatal(s, err)
	}
	for i, v := range in {
		if s.Data[i] != v {
			t.Errorf("%d: %v != %v", i, s.Data[i], v)
		}
	}
}

func Test24Bit(t *testing.T) {
	h := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\xbb\x00\x00\x00\x00\x00\x00\x03\x00\x18\x00data\x06\x00\x00\x00")
	h = append(h, 0, 0, 0x40, 0, 0, 0xc0) // +0.5, -0.5
	p := filepath.Join(t.TempDir(), "b.wav")
	os.WriteFile(p, h, 0o644)
	s, err := Read(p)
	if err != nil || math.Abs(float64(s.Data[0])-0.5) > 1e-6 || math.Abs(float64(s.Data[1])+0.5) > 1e-6 {
		t.Fatal(s, err)
	}
}
