package stretch

import (
	"math"
	"testing"
)

func TestStretchKeepsPitchAndTiming(t *testing.T) {
	const sr = 48000
	n := sr * 4
	in := make([]float32, n*2)
	for i := 0; i < n; i++ {
		v := float32(0.3 * math.Sin(2*math.Pi*440*float64(i)/sr))
		if i%(sr/2) < 50 { // a click every half second
			v = 0.9
		}
		in[2*i], in[2*i+1] = v, v
	}
	outN := int(math.Round(float64(n) * 150 / 154))
	out := Stretch(in, 2, outN)
	if len(out) != outN*2 {
		t.Fatal("length", len(out)/2, outN)
	}
	// pitch: zero crossings of the sine between clicks
	cross := 0
	a, b := sr/10, sr/2-sr/10 // inside the first half second, away from clicks
	for i := a; i < b; i++ {
		if (out[2*i] < 0) != (out[2*i+2] < 0) {
			cross++
		}
	}
	f := float64(cross) / 2 / (float64(b-a) / sr)
	if math.Abs(f-440) > 3 {
		t.Fatalf("pitch %.1f Hz", f)
	}
	// timing: the click at 2 s must land at 2 s * 150/154
	want := 2 * sr * 150 / 154
	peak := want - 2000
	for i := want - 2000; i < want+2000; i++ {
		if out[2*i] > out[2*peak] {
			peak = i
		}
	}
	if d := math.Abs(float64(peak-want)) / sr * 1000; d > 6 {
		t.Fatalf("click %.1f ms off", d)
	}
}

func TestStretchSilenceKeepsTiming(t *testing.T) {
	const sr = 48000
	n := sr * 6
	in := make([]float32, n)
	for i := 0; i < n; i += sr * 60 / 150 { // clicks on the beats at 150 BPM, silence between
		for j := 0; j < 30 && i+j < n; j++ {
			in[i+j] = 0.9
		}
	}
	out := Stretch(in, 1, n*150/154)
	for b := 1; b < 12; b++ {
		want := b * sr * 60 / 154
		peak := want - 1000
		for i := want - 1000; i < want+1000; i++ {
			if out[i] > out[peak] {
				peak = i
			}
		}
		if d := math.Abs(float64(peak-want)) / sr * 1000; d > 6 {
			t.Fatalf("beat %d: %.1f ms off", b, d)
		}
	}
}
