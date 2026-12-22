package stretch

import (
	"math"
	"testing"
)

func freq(x []float32, sr int) float64 {
	cross := 0
	for i := 1; i < len(x); i++ {
		if (x[i-1] < 0) != (x[i] < 0) {
			cross++
		}
	}
	return float64(cross) / 2 / (float64(len(x)) / float64(sr))
}

func TestPitchKeepsLength(t *testing.T) {
	const sr = 48000
	in := make([]float32, sr*3)
	for i := range in {
		in[i] = float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/sr))
	}
	for _, st := range []float64{-4, 3, 0.5} {
		out := Process(in, 1, st, len(in))
		if len(out) != len(in) {
			t.Fatal("length", len(out))
		}
		want := 440 * math.Pow(2, st/12)
		if f := freq(out[sr/2:sr*5/2], sr); math.Abs(f-want) > 1.5 {
			t.Fatalf("%+g st: %.1f Hz, want %.1f", st, f, want)
		}
	}
}
