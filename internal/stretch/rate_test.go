package stretch

import (
	"math"
	"testing"
)

func TestRate(t *testing.T) {
	in := make([]float32, 2*20000)
	for i := range in {
		in[i] = float32(.5*math.Sin(float64(i/2)*.13) + .2*math.Sin(float64(i)*1.1))
	}
	for _, r := range [][2]int{{44100, 48000}, {96000, 48000}, {88200, 48000}, {22050, 48000}, {48000, 44100}} {
		a, b := Rate(in, 2, r[0], r[1]), Resample(in, 2, float64(r[0])/float64(r[1]))
		if len(a) != len(b) {
			t.Fatal(r, len(a), len(b))
		}
		for i := 200; i < len(a)-200; i++ {
			if math.Abs(float64(a[i]-b[i])) > 1e-5 {
				t.Fatal(r, i, a[i], b[i])
			}
		}
	}
}
