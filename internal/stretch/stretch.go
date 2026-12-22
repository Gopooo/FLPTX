// Package stretch changes the length of audio without changing its pitch.
//
// The audio is cut at each drum hit. Every hit is put exactly where it belongs on the new
// timeline and its attack is copied as it is; the length is taken from or added to the
// space between hits. There, the audio is copied in long untouched pieces joined by short
// crossfades placed where the waveforms line up (SOLA), so bass and pads do not phase.
package stretch

import "math"

const (
	seg     = 4096 // longest piece copied as it is between two joins (85 ms at 48 kHz)
	xfade   = 384  // join length (8 ms)
	search  = 480  // how far a join may move to line up (10 ms: covers one 50 Hz period)
	corrLen = 1024 // waveform compared when lining up
	block   = 128  // resolution of the hit detector
	attack  = 1536 // the start of each hit, copied as it is (32 ms)
	minGap  = 4800 // hits closer than this (100 ms) are kept together
)

// Stretch returns outFrames frames of interleaved audio with ch channels, made from in.
func Stretch(in []float32, ch, outFrames int) []float32 {
	n := len(in) / ch
	out := make([]float32, outFrames*ch)
	if n == 0 || outFrames == 0 {
		return out
	}
	if n == outFrames {
		copy(out, in)
		return out
	}
	mono := make([]float32, n)
	for i := range mono {
		var s float32
		for c := 0; c < ch; c++ {
			s += in[i*ch+c]
		}
		mono[i] = s
	}
	ratio := float64(outFrames) / float64(n)
	cuts := []int{0}
	for _, h := range onsets(mono) {
		if h-cuts[len(cuts)-1] >= minGap && n-h >= minGap {
			cuts = append(cuts, h)
		}
	}
	cuts = append(cuts, n)
	for k := 0; k+1 < len(cuts); k++ {
		a, b := cuts[k], cuts[k+1]
		oa, ob := int(math.Round(float64(a)*ratio)), int(math.Round(float64(b)*ratio))
		if k+2 == len(cuts) {
			ob = outFrames
		}
		keep := 0
		if k > 0 {
			keep = min(attack, (b-a)/3, (ob-oa)/3)
		}
		dst := out[oa*ch : ob*ch]
		copy(dst, in[a*ch:(a+keep)*ch])
		plain(in[(a+keep)*ch:b*ch], mono[a+keep:b], ch, dst[keep*ch:])
	}
	return out
}

// plain fills out (interleaved, ch channels) from in, with joins anywhere. mono is in summed.
func plain(in, mono []float32, ch int, out []float32) {
	n, m := len(in)/ch, len(out)/ch
	if m == 0 {
		return
	}
	sg := max(256, min(seg, n/4, m/4))
	xf, win := min(xfade, sg/4), min(search, sg/2)
	cl := min(corrLen, sg)
	if n < 3*xf+win || m < 3*xf { // a sliver: resample it, too short to hear the pitch
		for i := 0; i < m; i++ {
			x := float64(i) * float64(n-1) / math.Max(1, float64(m-1))
			a := int(x)
			b := min(a+1, n-1)
			f := float32(x - float64(a))
			for c := 0; c < ch; c++ {
				out[i*ch+c] = in[a*ch+c]*(1-f) + in[b*ch+c]*f
			}
		}
		return
	}
	ratio := float64(m) / float64(n)
	put := func(o, p, cnt int) { // copy cnt frames from p to o
		for k := 0; k < cnt && o+k < m && p+k < n; k++ {
			copy(out[(o+k)*ch:(o+k+1)*ch], in[(p+k)*ch:(p+k+1)*ch])
		}
	}
	// the output up to o, and xf frames past it (the natural continuation), is written; i is
	// the frame of in that continues it
	o, i := min(sg, m), min(sg, n)
	put(0, 0, sg+xf)
	for o < m {
		nominal := int(math.Round(float64(o) / ratio))
		p := lineUp(mono, i, nominal, win, cl, n)
		for k := 0; k < xf && o+k < m; k++ { // join: natural continuation -> p
			w := (float32(k) + 0.5) / float32(xf)
			for c := 0; c < ch; c++ {
				v := float32(0)
				if p+k < n {
					v = in[(p+k)*ch+c]
				} else if n > 0 {
					v = in[(n-1)*ch+c]
				}
				out[(o+k)*ch+c] = out[(o+k)*ch+c]*(1-w) + v*w
			}
		}
		put(o+xf, p+xf, sg)
		o, i = o+sg, p+sg
		if p+xf >= n { // nothing left to copy: hold the last frame
			for k := o; k < m; k++ {
				copy(out[k*ch:(k+1)*ch], in[(n-1)*ch:n*ch])
			}
			break
		}
	}
	// end on the last frames of in, so that the next piece (a hit, cut from the same
	// recording) follows on without a click
	tail := min(2*xf, m/4, n)
	for k := 0; k < tail; k++ {
		w := (float32(k) + 0.5) / float32(tail)
		for c := 0; c < ch; c++ {
			q := (m-tail+k)*ch + c
			out[q] = out[q]*(1-w) + in[(n-tail+k)*ch+c]*w
		}
	}
}

// lineUp finds the frame near nominal whose waveform best continues the one at nat. Ties
// and silence keep nominal, so the timing stays exact.
func lineUp(mono []float32, nat, nominal, win, cl, n int) int {
	lo, hi := max(0, nominal-win), min(n-cl-1, nominal+win)
	if hi < lo || nat+cl >= n {
		return max(0, min(nominal, n-1))
	}
	var ref float64
	for k := 0; k < cl; k += 2 {
		ref += float64(mono[nat+k]) * float64(mono[nat+k])
	}
	score := func(p, st int) float64 {
		var s, e float64
		for k := 0; k < cl; k += st {
			b := float64(mono[p+k])
			s += float64(mono[nat+k]) * b
			e += b * b
		}
		if e == 0 || ref == 0 {
			return 0
		}
		return s / math.Sqrt(e*ref/2)
	}
	// a slight pull towards nominal: on repeating sounds many places fit equally well
	pull := func(p int) float64 { return 0.03 * math.Abs(float64(p-nominal)) / float64(win) }
	best := max(lo, min(hi, nominal))
	bs := score(best, 4) - pull(best)
	for p := lo; p <= hi; p += 2 {
		if s := score(p, 4) - pull(p); s > bs {
			best, bs = p, s
		}
	}
	c := best
	bs = score(c, 1) - pull(c)
	for p := max(lo, c-2); p <= min(hi, c+2); p++ {
		if s := score(p, 1) - pull(p); s > bs {
			best, bs = p, s
		}
	}
	return best
}

// onsets gives the frames where a hit starts: energy jumping well above the recent level.
func onsets(m []float32) []int {
	nb := len(m) / block
	e := make([]float64, nb)
	var peak float64
	for b := range e {
		var s float64
		for _, v := range m[b*block : (b+1)*block] {
			s += float64(v) * float64(v)
		}
		e[b] = s
		peak = math.Max(peak, s)
	}
	var hits []int
	for b := 4; b < nb; b++ {
		prev := (e[b-1] + e[b-2] + e[b-3] + e[b-4]) / 4
		if e[b] > 4*prev && e[b] > peak*1e-3 {
			hits = append(hits, b*block)
		}
	}
	return hits
}
