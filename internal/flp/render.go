package flp

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/stretch"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// renderer writes copies of clips with their clip gain and fader automation applied. FL Studio
// has no clip gain, and an FL mixer track cannot go above +5.6 dB; a copy of the audio with
// the volume in it sounds the same whatever the version, and stays editable as a normal clip.
type renderer struct {
	dir       string
	done      map[string]string
	count     map[string]int
	last      string
	snd       *wav.Sound
	made      int
	pairPath  string
	pair      *wav.Sound
	stretched int
	failed    []string
	dirFailed bool
}

func newRenderer(dir string) *renderer {
	return &renderer{dir: dir, done: map[string]string{}, count: map[string]int{}}
}

// faderEnvelopes sums the fader automation of each line's mixer track and of the buses it goes
// through, as changes from the static fader level, which the FL mixer already has.
func faderEnvelopes(m *ptx.Mixer, lines []ptx.AudioLine) []ptx.Envelope {
	out := make([]ptx.Envelope, len(lines))
	if m == nil {
		return out
	}
	byName := map[string]int{}
	for i, t := range m.Tracks {
		if _, ok := byName[t.Name]; !ok {
			byName[t.Name] = i
		}
	}
	fed := map[int]bool{}
	for _, t := range m.Tracks {
		for _, o := range t.Outputs {
			fed[o.Target] = true
		}
	}
	var masters []int
	for i, t := range m.Tracks {
		if strings.Contains(strings.ToLower(t.Name), "master") && t.Volume != nil && !fed[i] &&
			len(t.Outputs) > 0 && t.Outputs[0].Target < 0 {
			masters = append(masters, i)
		}
	}
	for li, l := range lines {
		t, ok := byName[l.Name]
		if !ok {
			continue
		}
		var parts []ptx.Envelope
		add := func(tr ptx.MixTrack) {
			if tr.Volume != nil && len(tr.Outputs) > 0 {
				rel := make(ptx.Envelope, len(tr.Volume))
				for i, p := range tr.Volume {
					rel[i] = ptx.GainPoint{At: p.At, DB: p.DB - tr.Outputs[0].DB}
				}
				parts = append(parts, rel)
			}
		}
		hw := ""
		for depth := 0; t >= 0 && depth < 16; depth++ {
			tr := m.Tracks[t]
			add(tr)
			if len(tr.Outputs) == 0 {
				break
			}
			if tr.Outputs[0].Target < 0 {
				hw = tr.Outputs[0].Bus
			}
			t = tr.Outputs[0].Target
		}
		// A Pro Tools master fader sits on a hardware output: it acts on whatever ends there.
		for _, i := range masters {
			if hw != "" && m.Tracks[i].Outputs[0].Bus == hw {
				add(m.Tracks[i])
			}
		}
		out[li] = sumEnvelopes(parts)
	}
	return out
}

// sumEnvelopes adds curves that are linear between their points: the sum is linear between the
// points of all of them.
func sumEnvelopes(e []ptx.Envelope) ptx.Envelope {
	switch len(e) {
	case 0:
		return nil
	case 1:
		return e[0]
	}
	var at []int64
	seen := map[int64]bool{}
	for _, x := range e {
		for _, p := range x {
			if !seen[p.At] {
				seen[p.At] = true
				at = append(at, p.At)
			}
		}
	}
	sortInt64(at)
	out := make(ptx.Envelope, len(at))
	for i, a := range at {
		v := 0.0
		for _, x := range e {
			v += x.At(a)
		}
		out[i] = ptx.GainPoint{At: a, DB: v}
	}
	return out
}

func sortInt64(a []int64) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// moves reports whether a clip needs a copy: some gain away from 0 dB over the clip.
func moves(c ptx.AudioClip, fader ptx.Envelope) bool {
	if c.Stretch > 0 || c.Pitch != 0 || c.Gain != nil && !c.Gain.Flat(0) {
		return true
	}
	if fader == nil {
		return false
	}
	// only the part of the fader curve under the clip matters
	if math.Abs(fader.At(c.Start)) > 0.01 || math.Abs(fader.At(c.Start+c.Length)) > 0.01 {
		return true
	}
	for _, p := range fader {
		if p.At > c.Start && p.At < c.Start+c.Length && math.Abs(p.DB) > 0.01 {
			return true
		}
	}
	return false
}

// clip returns the path of a copy of the clip's audio with its volume in it, starting at the
// clip's first sample. ok is false when no copy is needed or it could not be made.
func (r *renderer) clip(src string, c ptx.AudioClip, fader ptx.Envelope) (string, bool) {
	return r.clipPan(src, c, fader, nil)
}

// clipPan is clip with the track's pan automation (one curve per source channel, or one for
// all): the copy is then stereo, its pan baked in, for a channel left in the centre.
func (r *renderer) clipPan(src string, c ptx.AudioClip, fader ptx.Envelope, pans []ptx.Envelope) (string, bool) {
	if !moves(c, fader) && pans == nil {
		return "", false
	}
	key := fmt.Sprintf("%s|%d|%d|%v|%v|%v|%v", src, c.SrcOffset, c.Length, c.Gain, fader, c.Stretch, c.Pitch)
	if fader != nil || pans != nil {
		key += fmt.Sprint("|", c.Start, "|", pans)
	}
	if p, ok := r.done[key]; ok {
		return p, true
	}
	fail := func(why string) (string, bool) {
		r.failed = append(r.failed, filepath.Base(src)+": "+why)
		return "", false
	}
	if r.last != src {
		s, err := wav.Read(src)
		if err != nil {
			r.last, r.snd = src, nil
			return fail(err.Error())
		}
		r.last, r.snd = src, s
	}
	if r.snd == nil {
		return fail("could not be read")
	}
	s := r.snd
	a, b := int(c.SrcOffset), int(c.SrcOffset+c.SrcSpan())
	if a < 0 || a >= s.Frames() {
		return fail("the clip is outside the file")
	}
	b = min(b, s.Frames())
	if !r.dirFailed {
		if err := os.MkdirAll(r.dir, 0o755); err != nil {
			r.dirFailed = true
		}
	}
	if r.dirFailed {
		return fail("the folder for the copies could not be created")
	}
	out := make([]float32, (b-a)*s.Channels)
	for i := a; i < b; i++ {
		g := float32(1)
		if c.Gain != nil {
			db := c.Gain.At(int64(i))
			g = float32(math.Pow(10, db/20))
			if db <= -143 {
				g = 0
			}
		}
		for ch := 0; ch < s.Channels; ch++ {
			out[(i-a)*s.Channels+ch] = s.Data[i*s.Channels+ch] * g
		}
	}
	if c.Stretch > 0 || c.Pitch != 0 { // Elastic Audio: speed and pitch changed apart
		n := b - a
		if c.Stretch > 0 {
			n = int(math.Round(float64(b-a) * c.Stretch))
		}
		if pp, side := stretch.Partner(src); pp != "" && s.Channels == 1 {
			if r.pairPath != pp {
				r.pairPath, r.pair = pp, nil
				if ps, err := wav.Read(pp); err == nil && ps.Channels == 1 && ps.Rate == s.Rate {
					r.pair = ps
				}
			}
			if r.pair != nil { // both sides of the stereo pair get the same joins
				out = stretch.Pair(s.Data, r.pair.Data, side, a, b, n, c.Pitch, func(i int) float32 {
					if c.Gain == nil {
						return 1
					}
					db := c.Gain.At(int64(i))
					if db <= -143 {
						return 0
					}
					return float32(math.Pow(10, db/20))
				})
			} else {
				out = stretch.Process(out, s.Channels, c.Pitch, n)
			}
		} else {
			out = stretch.Process(out, s.Channels, c.Pitch, n)
		}
	}
	if fader != nil {
		for i := 0; i < len(out)/s.Channels; i++ {
			db := fader.At(c.Start + int64(i))
			g := float32(math.Pow(10, db/20))
			if db <= -143 {
				g = 0
			}
			for ch := 0; ch < s.Channels; ch++ {
				out[i*s.Channels+ch] *= g
			}
		}
	}
	stem := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	r.count[stem]++
	tag := "vol"
	switch {
	case c.Pitch != 0:
		tag = fmt.Sprintf("pitch %+g", c.Pitch)
		r.stretched++
	case c.Stretch > 0:
		tag = "stretched"
		r.stretched++
	}
	p := filepath.Join(r.dir, fmt.Sprintf("%s - %s %d.wav", stem, tag, r.count[stem]))
	nch := s.Channels
	if pans != nil {
		out, nch = panned(out, s.Channels, c.Start, pans), 2
	}
	if err := wav.WriteFloat(p, s.Rate, nch, out); err != nil {
		return fail(err.Error())
	}
	r.done[key] = p
	r.made++
	return p, true
}

// linAt reads a curve with straight lines between its points.
func linAt(e ptx.Envelope, p int64) float64 {
	i := sort.Search(len(e), func(i int) bool { return e[i].At > p })
	switch {
	case i == 0:
		return e[0].DB
	case i == len(e):
		return e[len(e)-1].DB
	}
	a, b := e[i-1], e[i]
	if b.At == a.At {
		return b.DB
	}
	return a.DB + (b.DB-a.DB)*float64(p-a.At)/float64(b.At-a.At)
}

// panned spreads ch channels over left and right, each channel by its pan curve (-100 left,
// 100 right) at timeline sample start+i. The law is FL Studio's: full level in the centre,
// the far side fading out.
func panned(in []float32, ch int, start int64, pans []ptx.Envelope) []float32 {
	n := len(in) / ch
	out := make([]float32, 2*n)
	for i := 0; i < n; i++ {
		for q := 0; q < ch; q++ {
			p := linAt(pans[min(q, len(pans)-1)], start+int64(i)) / 100
			gl, gr := float32(math.Min(1, 1-p)), float32(math.Min(1, 1+p))
			v := in[i*ch+q]
			out[2*i] += v * gl
			out[2*i+1] += v * gr
		}
	}
	return out
}

// FaderCurves is, for each line, the fader automation on its way to the output (the tracks
// and buses it goes through, and a master fader on that output), relative to the faders'
// saved positions. Nil for a line whose faders do not move.
func FaderCurves(m *ptx.Mixer, lines []ptx.AudioLine) []ptx.Envelope {
	return faderEnvelopes(m, lines)
}
