package stretch

import (
	"os"
	"regexp"
	"strings"
)

var sideRe = regexp.MustCompile(`(?i)\.([LR])(\.[a-z0-9]+)$`)

// Partner gives the other half of a stereo pair that Pro Tools saves as two mono files
// ("Beat.L.wav" and "Beat.R.wav"), and the side of path (0 left, 1 right). It returns ""
// when there is none on disk.
func Partner(path string) (partner string, side int) {
	m := sideRe.FindStringSubmatchIndex(path)
	if m == nil {
		return "", -1
	}
	l := path[m[2]:m[3]]
	other, side := "R", 0
	if strings.EqualFold(l, "R") {
		other, side = "L", 1
	}
	if l == strings.ToLower(l) {
		other = strings.ToLower(other)
	}
	p := path[:m[2]] + other + path[m[3]:]
	if _, err := os.Stat(p); err != nil {
		return "", -1
	}
	return p, side
}

// Pair pitches (by semitones) and stretches the frames a..b of a mono file together with the same frames of its stereo
// partner, so that both sides get the same joins and the stereo image stays whole, and
// returns this side only. gain gives the volume of each source frame.
func Pair(self, partner []float32, side, a, b, outFrames int, semitones float64, gain func(int) float32) []float32 {
	in := make([]float32, 2*(b-a))
	for i := a; i < b; i++ {
		g := gain(i)
		var o float32
		if i < len(partner) {
			o = partner[i]
		}
		in[2*(i-a)+side] = self[i] * g
		in[2*(i-a)+1-side] = o * g
	}
	st := Process(in, 2, semitones, outFrames)
	out := make([]float32, outFrames)
	for i := range out {
		out[i] = st[2*i+side]
	}
	return out
}
