package flp

import (
	"fmt"
	"math"
	"sort"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

// A send whose level or mute is automated (in rap sessions: a delay send opened for a few
// words, the "delay throw") cannot be a fixed send level in FL. It becomes a track of its
// own: the same clips, rendered with the send's level and the source's fader, cut to the
// moments the send is open, with the same effects as the source track, going to the return
// only. The source track's own send is turned off so nothing plays twice.

// stepAt reads a mute curve (1 muted, 0 open) as steps: the last point at or before p.
func stepAt(e ptx.Envelope, p int64) bool {
	i := sort.Search(len(e), func(i int) bool { return e[i].At > p })
	if i == 0 {
		return e[0].DB >= 0.5
	}
	return e[i-1].DB >= 0.5
}

// openSpans gives the sample ranges where a send plays.
func openSpans(o ptx.Output, from, to int64) [][2]int64 {
	if o.MuteAuto == nil {
		if o.Muted {
			return nil
		}
		return [][2]int64{{from, to}}
	}
	var out [][2]int64
	cur, start := !stepAt(o.MuteAuto, from), from
	for _, p := range o.MuteAuto {
		if p.At <= from || p.At >= to {
			continue
		}
		open := p.DB < 0.5
		if open == cur {
			continue
		}
		if cur {
			out = append(out, [2]int64{start, p.At})
		}
		cur, start = open, p.At
	}
	if cur {
		out = append(out, [2]int64{start, to})
	}
	return out
}

// sendCurve is the level the send's copy plays at: the source fader (post-fader send) plus
// the send level, silent where the send is muted.
func sendCurve(t ptx.MixTrack, o ptx.Output) ptx.Envelope {
	var at []int64
	for _, e := range []ptx.Envelope{t.Volume, o.LevelAuto} {
		for _, p := range e {
			at = append(at, p.At)
		}
	}
	for i, p := range o.MuteAuto { // steps: the old state up to the sample before
		if i > 0 && (p.DB >= 0.5) != (o.MuteAuto[i-1].DB >= 0.5) {
			at = append(at, p.At-1, p.At)
		}
	}
	if len(at) == 0 {
		at = []int64{0}
	}
	sort.Slice(at, func(a, b int) bool { return at[a] < at[b] })
	level := func(p int64) float64 {
		db := o.DB
		if o.LevelAuto != nil {
			db = o.LevelAuto.At(p)
		}
		if t.Volume != nil {
			db += t.Volume.At(p)
		} else if len(t.Outputs) > 0 {
			db += t.Outputs[0].DB
		}
		if (o.MuteAuto != nil && stepAt(o.MuteAuto, p)) || (o.MuteAuto == nil && o.Muted) {
			return -144
		}
		return math.Max(db, -144)
	}
	var e ptx.Envelope
	for i, p := range at {
		if i > 0 && p == at[i-1] {
			continue
		}
		e = append(e, ptx.GainPoint{At: p, DB: level(p)})
	}
	return e
}

// cutClip keeps the parts of a clip inside the spans (a little after each, for the attack of
// the next word not to click in), in source samples as well.
func cutClip(c ptx.AudioClip, spans [][2]int64, tail int64) []ptx.AudioClip {
	var out []ptx.AudioClip
	for _, s := range spans {
		a, b := max(c.Start, s[0]), min(c.Start+c.Length, s[1]+tail)
		if b-a < 64 {
			continue
		}
		n := c
		n.Start, n.Length = a, b-a
		n.SrcOffset = c.SrcOffset + (ptx.AudioClip{Length: a - c.Start, Stretch: c.Stretch}).SrcSpan()
		if a != c.Start {
			n.FadeIn = 0
		}
		if b != c.Start+c.Length {
			n.FadeOut = 0
		}
		n.Gain = c.Gain
		out = append(out, n)
	}
	return out
}

// splitAutomatedSends returns the mixer and lines with, for each automated send, copies of
// what feeds it, and a line of report for each. The send can be on a bus: every track whose
// output leads to the bus gets a copy, and each track on the way (the bus included) a mirror
// with the same effects, so the copy is processed like the original before reaching the
// return.
func splitAutomatedSends(m *ptx.Mixer, lines []ptx.AudioLine, sr int) (*ptx.Mixer, []ptx.AudioLine, []string) {
	if m == nil {
		return m, lines, nil
	}
	byName := map[string]int{}
	for i, t := range m.Tracks {
		if _, ok := byName[t.Name]; !ok {
			byName[t.Name] = i
		}
	}
	// path from a track to everything its main output reaches
	path := func(t int) []int {
		var p []int
		for d := 0; t >= 0 && d < 32; d++ {
			p = append(p, t)
			if len(m.Tracks[t].Outputs) == 0 {
				break
			}
			t = m.Tracks[t].Outputs[0].Target
		}
		return p
	}
	nm := &ptx.Mixer{Tracks: append([]ptx.MixTrack(nil), m.Tracks...), Centred: m.Centred}
	taken := map[string]bool{}
	for _, t := range m.Tracks {
		taken[t.Name] = true
	}
	var rep []string
	var added []ptx.AudioLine
	for bi, b := range m.Tracks {
		for k := 1; k < len(b.Outputs); k++ {
			o := b.Outputs[k]
			if o.Target < 0 || (o.MuteAuto == nil && o.LevelAuto == nil) {
				continue
			}
			ret := m.Tracks[o.Target].Name
			mirror := map[int]int{} // track -> its mirror in nm
			var mk func(t int, rest []int) int
			mk = func(t int, rest []int) int { // rest: the path after t, up to the bus
				if i, ok := mirror[t]; ok {
					return i
				}
				name := m.Tracks[t].Name + " > " + ret
				for n := 2; taken[name]; n++ {
					name = fmt.Sprintf("%s > %s %d", m.Tracks[t].Name, ret, n)
				}
				taken[name] = true
				src := m.Tracks[t]
				nt := ptx.MixTrack{Name: name, Plugins: src.Plugins}
				if t == bi {
					nt.Volume = sendCurve(src, o)
					nt.Outputs = []ptx.Output{{Bus: o.Bus, Target: o.Target, Pan: o.Pan}}
				} else {
					next := mk(rest[0], rest[1:])
					out := src.Outputs[0]
					out.Target, out.Bus = next, nt.Name
					out.MuteAuto, out.LevelAuto = nil, nil
					nt.Volume, nt.Outputs = src.Volume, []ptx.Output{out}
				}
				nm.Tracks = append(nm.Tracks, nt)
				mirror[t] = len(nm.Tracks) - 1
				return mirror[t]
			}
			var feeders []string
			opens := 0
			for _, l := range lines {
				ti, ok := byName[l.Name]
				if !ok {
					continue
				}
				p := path(ti)
				at := -1
				for j, x := range p {
					if x == bi {
						at = j
						break
					}
				}
				if at < 0 {
					continue
				}
				c := l
				c.Clips = nil
				for _, cl := range l.Clips {
					if cl.Muted {
						continue
					}
					spans := openSpans(o, cl.Start, cl.Start+cl.Length)
					if l.Channel == 0 {
						opens += len(spans)
					}
					c.Clips = append(c.Clips, cutClip(cl, spans, int64(sr)/20)...)
				}
				if len(c.Clips) > 0 { // mirrors only for tracks that play while the send is open
					c.Name = nm.Tracks[mk(ti, p[1:at+1])].Name
					added = append(added, c)
					if l.Channel == 0 {
						feeders = append(feeders, l.Name)
					}
				}
			}
			if len(mirror) == 0 {
				continue
			}
			ns := &nm.Tracks[bi]
			ns.Outputs = append([]ptx.Output(nil), ns.Outputs...)
			ns.Outputs[k].Muted, ns.Outputs[k].MuteAuto, ns.Outputs[k].LevelAuto = true, nil, nil
			rep = append(rep, fmt.Sprintf("%s: automated send to %s (%d moments), made from %s on tracks of their own",
				b.Name, ret, opens, joinShort(feeders)))
		}
	}
	return nm, mergeAfter(lines, added), rep
}

func joinShort(s []string) string {
	seen := map[string]bool{}
	var u []string
	for _, x := range s {
		if !seen[x] {
			seen[x] = true
			u = append(u, x)
		}
	}
	if len(u) > 4 {
		return fmt.Sprintf("%s, %s, %s and %d more", u[0], u[1], u[2], len(u)-3)
	}
	out := ""
	for i, x := range u {
		if i > 0 {
			out += ", "
		}
		out += x
	}
	return out
}

// mergeAfter puts each added line after the last line of the track it comes from.
func mergeAfter(lines, added []ptx.AudioLine) []ptx.AudioLine {
	var out []ptx.AudioLine
	used := make([]bool, len(added))
	for i, l := range lines {
		out = append(out, l)
		if i+1 < len(lines) && lines[i+1].Name == l.Name {
			continue // after the last channel of the track
		}
		for j, a := range added {
			if !used[j] && len(a.Name) > len(l.Name)+3 && a.Name[:len(l.Name)+3] == l.Name+" > " {
				out = append(out, a)
				used[j] = true
			}
		}
	}
	for j, a := range added {
		if !used[j] {
			out = append(out, a)
		}
	}
	return out
}
