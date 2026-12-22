package stretch

import "math"

// Process changes the pitch by semitones and makes the result outFrames long: the audio is
// resampled (which moves pitch and speed together), then stretched back to length.
func Process(in []float32, ch int, semitones float64, outFrames int) []float32 {
	if semitones != 0 {
		in = Resample(in, ch, math.Pow(2, semitones/12))
	}
	return Stretch(in, ch, outFrames)
}

const taps = 16 // windowed-sinc half length

// Resample plays in at speed (2 = an octave up, half as long), with a windowed-sinc filter
// that also keeps a raised pitch from folding its highs back down.
func Resample(in []float32, ch int, speed float64) []float32 {
	n := len(in) / ch
	m := int(math.Floor(float64(n) / speed))
	out := make([]float32, m*ch)
	cut := math.Min(1, 1/speed) // low-pass when reading faster
	w := int(math.Ceil(taps / cut))
	for j := 0; j < m; j++ {
		x := float64(j) * speed
		c := int(x)
		var acc [8]float64
		var norm float64
		for k := c - w + 1; k <= c+w; k++ {
			if k < 0 || k >= n {
				continue
			}
			t := (x - float64(k)) * cut
			h := lanczos(t)
			if math.Abs(t) >= taps {
				continue
			}
			norm += h
			for q := 0; q < ch && q < 8; q++ {
				acc[q] += h * float64(in[k*ch+q])
			}
		}
		if norm == 0 {
			continue
		}
		for q := 0; q < ch && q < 8; q++ {
			out[j*ch+q] = float32(acc[q] / norm)
		}
	}
	return out
}

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	return math.Sin(math.Pi*x) / (math.Pi * x)
}

// Glide plays in at a speed that changes: speed(i) is the one of output sample i. It stops at the end of in, or
// after n samples.
func Glide(in []float32, ch, n int, speed func(i int) float64) []float32 {
	total := len(in) / ch
	out := make([]float32, 0, min(n, total*4)*ch)
	x := 0.0
	for i := 0; i < n && x < float64(total); i++ {
		v := speed(i)
		cut := math.Min(1, 1/v)
		w := int(math.Ceil(taps / cut))
		c := int(x)
		var acc [8]float64
		var norm float64
		for k := max(0, c-w+1); k <= min(total-1, c+w); k++ {
			t := (x - float64(k)) * cut
			if math.Abs(t) >= taps {
				continue
			}
			h := lanczos(t)
			norm += h
			for q := 0; q < ch && q < 8; q++ {
				acc[q] += h * float64(in[k*ch+q])
			}
		}
		for q := 0; q < ch; q++ {
			if norm == 0 || q > 7 {
				out = append(out, 0)
			} else {
				out = append(out, float32(acc[q]/norm))
			}
		}
		x += v
	}
	return out
}

// lanczos is sinc(t) * sinc(t/taps), from a table.
func lanczos(t float64) float64 {
	x := math.Abs(t) * fine
	i := int(x)
	if i >= taps*fine {
		return 0
	}
	x -= float64(i)
	return table[i]*(1-x) + table[i+1]*x
}

const fine = 2048

var table = func() (l [taps*fine + 2]float64) {
	for i := range l {
		if t := float64(i) / fine; t < taps {
			l[i] = sinc(t) * sinc(t/taps)
		}
	}
	return l
}()
