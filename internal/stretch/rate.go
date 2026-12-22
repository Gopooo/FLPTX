package stretch

import (
	"math"
	"runtime"
	"sync"
)

// Rate converts sound from one sample rate to another. It gives what Resample gives, faster: the positions
// between two samples come back in a cycle, so each filter is worked out once.
func Rate(in []float32, ch, from, to int) []float32 {
	a, b := from, to
	for b != 0 {
		a, b = b, a%b
	}
	step, phases := from/a, to/a // output j is at j*step/phases
	if from == to || phases > 2000 {
		return Resample(in, ch, float64(from)/float64(to))
	}
	speed := float64(from) / float64(to)
	n := len(in) / ch
	m := int(math.Floor(float64(n) / speed))
	cut := math.Min(1, 1/speed)
	w := int(math.Ceil(taps / cut))
	bank := make([][]float32, phases)
	for p := range bank {
		x, sum := float64(p)/float64(phases), 0.0
		f := make([]float64, 2*w)
		for k := range f {
			if t := (x - float64(k-w+1)) * cut; math.Abs(t) < taps {
				f[k] = sinc(t) * sinc(t/taps)
				sum += f[k]
			}
		}
		bank[p] = make([]float32, 2*w)
		for k := range f {
			bank[p][k] = float32(f[k] / sum)
		}
	}
	out := make([]float32, m*ch)
	work := func(j0, j1 int) {
		for j := j0; j < j1; j++ {
			at := int64(j) * int64(step)
			c, f := int(at/int64(phases))-w+1, bank[at%int64(phases)]
			for q := 0; q < ch; q++ {
				var v float32
				k0, k1 := max(0, -c), min(len(f), n-c)
				for k := k0; k < k1; k++ {
					v += f[k] * in[(c+k)*ch+q]
				}
				out[j*ch+q] = v
			}
		}
	}
	var wg sync.WaitGroup
	parts := runtime.NumCPU()
	for i := 0; i < parts; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); work(m*i/parts, m*(i+1)/parts) }()
	}
	wg.Wait()
	return out
}
