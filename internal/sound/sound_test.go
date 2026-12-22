package sound

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// Each file is the same 440 Hz tone at an eighth of full scale, 0.6 s at 48 kHz, made with ffmpeg.
func TestRead(t *testing.T) {
	l, _ := filepath.Glob("testdata/*")
	if len(l) != 7 {
		t.Fatal(l)
	}
	for _, p := range l {
		d, kind, err := Read(p)
		if err != nil {
			t.Error(p, err)
			continue
		}
		n := d.Last - d.First
		if d.Rate != 48000 || d.Channels != 1 || n < 28800 || n > 28800+3072 {
			t.Error(p, kind, d.Rate, d.Channels, d.First, d.Last)
		}
		x := d.Data[d.First+5000 : d.First+5000+12000]
		var a, b, e float64
		for i, v := range x {
			s, c := math.Sincos(2 * math.Pi * 440 / 48000 * float64(i))
			a, b, e = a+s*float64(v), b+c*float64(v), e+float64(v)*float64(v)
		}
		if tone := 2 * math.Hypot(a, b) / 12000; math.Abs(tone-.125) > .002 || math.Abs(math.Sqrt(2*e/12000)-tone) > .001 {
			t.Error(p, kind, "not the tone:", tone)
		}
	}
	// the start is where it should be
	for _, n := range []string{"a.m4a", "al.m4a", "a.flac", "a.ogg"} {
		d, _, _ := Read("testdata/" + n)
		if v := d.Data[d.First+27]; math.Abs(float64(v)-.125) > .02 {
			t.Error(n, "starts late or early", v)
		}
	}
	if _, _, err := Read("sound_test.go"); err == nil {
		t.Error("a text was read")
	}
}

// Damaged files give an error or a shorter sound, never a crash.
func TestDamaged(t *testing.T) {
	l, _ := filepath.Glob("testdata/*")
	f := filepath.Join(t.TempDir(), "x")
	for _, p := range l {
		b, _ := os.ReadFile(p)
		for i := 13; i < len(b); i += len(b)/60 + 1 {
			c := append([]byte(nil), b...)
			c[i] ^= 0x5b
			os.WriteFile(f, c, 0o644)
			Read(f)
			os.WriteFile(f, b[:i], 0o644)
			Read(f)
		}
	}
}
