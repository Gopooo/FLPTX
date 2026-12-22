package ptx

import (
	"math"
	"sort"
)

// LeftoverTempo checks a session with several tempos against its clips. Sessions can keep a tempo
// change nobody used: the clips then sit on the beats of one constant tempo all the way through,
// and not on those of the tempo map. It returns that tempo, or false when the map is right or the
// clips cannot tell.
func (a *PTXAudio) LeftoverTempo(ev []TempoEvent) (float64, bool) {
	from, sec := -1.0, 0.0 // when the tempo first changes
	for i := 1; i < len(ev) && from < 0; i++ {
		sec += (ev[i].Beats() - ev[i-1].Beats()) * 60 / ev[i-1].BPM
		if ev[i].BPM != ev[i-1].BPM {
			from = sec
		}
	}
	if from < 0 {
		return 0, false
	}
	var pos []float64
	for _, l := range a.Lines {
		if l.Inactive {
			continue
		}
		for _, c := range l.Clips {
			if p := float64(c.Start) / float64(a.SampleRate); p > from && !c.Muted {
				pos = append(pos, p)
			}
		}
	}
	if len(pos) < 12 {
		return 0, false
	}
	// share of the clips at one same distance from a beat, within 4 ms
	share := func(m []TempoEvent) float64 {
		var x []float64
		for _, p := range pos {
			at, k := 0.0, 0
			for k+1 < len(m) {
				d := (m[k+1].Beats() - m[k].Beats()) * 60 / m[k].BPM
				if at+d > p {
					break
				}
				at, k = at+d, k+1
			}
			l := 60 / m[k].BPM
			x = append(x, math.Mod(p-at, l))
		}
		sort.Float64s(x)
		best := 0
		for i, j := 0, 0; i < len(x); i++ {
			for x[i]-x[j] > 0.008 {
				j++
			}
			best = max(best, i-j+1)
		}
		return float64(best) / float64(len(x))
	}
	asIs := share(ev)
	bpm, top := 0.0, 0.0
	for _, e := range ev {
		if s := share([]TempoEvent{{BPM: e.BPM}}); s > top {
			bpm, top = e.BPM, s
		}
	}
	if top < 0.35 || top < 2*asIs {
		return 0, false
	}
	return bpm, true
}
