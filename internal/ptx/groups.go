package ptx

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Clip groups (0x262C > 0x262B): a placement whose u32 at 0x104F +20 is 1 points at a group
// instead of a region. A group is a window (offset, length) on an inner playlist. Inner
// playlists live in the second 0x1054 block, one 0x1052 per channel, in the order in which
// the groups' material first appears. Offsets in it are stored relative to zeroTicks.
type ptGroup struct {
	name   string
	id     int
	ch     int
	off    int64 // window start on the inner playlist
	length int64
	list   *pblock // inner playlist, nil if it could not be matched
}

var grpSuffixRe = regexp.MustCompile(`-\d+(\.[LR])?$`)

// groupBase strips the "-NN" window number: "X.grp_1-05.L" and "X.grp_1-09.L" share content.
func groupBase(n string) string { return grpSuffixRe.ReplaceAllString(n, "$1") }

func extractGroups(d []byte, top []*pblock, inner *pblock) []ptGroup {
	var gs []ptGroup
	for _, c := range top {
		if c.ct != 0x262C {
			continue
		}
		for _, b := range c.kids {
			if b.ct != 0x262B || len(b.kids) == 0 || b.kids[0].ct != 0x2628 {
				continue
			}
			k := b.kids[0]
			name, after := readPTString(d, k.off+2)
			src, ln, _ := parseThreePoint(d, after)
			e := k.off + k.size
			if e+7 > len(d) {
				continue
			}
			gs = append(gs, ptGroup{name: name, id: rd4(d, e+1), ch: rd2(d, e+5),
				off: src - int64(zeroTicks), length: ln})
		}
	}
	if inner == nil {
		return gs
	}
	var lists []*pblock
	for _, e := range inner.kids {
		if e.ct == 0x1052 {
			lists = append(lists, e)
		}
	}
	if matchGroups(gs, groupContents(d, top), lists) {
		return gs
	}
	// no usable table: all channels of one group id together identify the material
	members := map[int][]int{}
	var order []int
	for i, g := range gs {
		if _, ok := members[g.id]; !ok {
			order = append(order, g.id)
		}
		members[g.id] = append(members[g.id], i)
	}
	first := map[string]int{}
	next := 0
	for _, id := range order {
		key := ""
		for _, i := range members[id] {
			key += groupBase(gs[i].name) + "\x00"
		}
		at, ok := first[key]
		if !ok {
			at = next
			first[key] = at
			next += len(members[id])
		}
		for _, i := range members[id] {
			if p := at + gs[i].ch; p < len(lists) {
				gs[i].list = lists[p]
			}
		}
	}
	if next != len(lists) { // the layout is not what we think it is: do not guess
		for i := range gs {
			gs[i].list = nil
		}
	}
	return gs
}

// groupContents reads the group table (0x2424 > 0x2423): which content each group id shows.
// Contents are numbered in the order of the inner playlists.
func groupContents(d []byte, top []*pblock) []int {
	var t []int
	for _, b := range findByCT(top, 0x2423) {
		if b.off+6 > len(d) {
			return nil
		}
		t = append(t, rd4(d, b.off+2))
	}
	return t
}

// matchGroups gives each group its inner playlist from the table. Groups inside groups are stored
// out of order, so only the table tells them apart. A content has one playlist per channel.
// It reports false, leaving gs as it was, when the numbers do not add up.
func matchGroups(gs []ptGroup, table []int, lists []*pblock) bool {
	if len(table) == 0 {
		return false
	}
	chans := map[int]int{}
	for _, g := range gs {
		if g.id < 0 || g.id >= len(table) || table[g.id] < 0 || table[g.id] >= len(lists) {
			return false
		}
		c := table[g.id]
		chans[c] = max(chans[c], g.ch+1)
	}
	base, at := make([]int, len(chans)), 0
	for c := range base {
		if chans[c] == 0 {
			return false
		}
		base[c] = at
		at += chans[c]
	}
	if at != len(lists) {
		return false
	}
	for i, g := range gs {
		gs[i].list = lists[base[table[g.id]]+g.ch]
	}
	return true
}

// fadeDef is one entry of the fade list (0x2630 > 0x262F).
type fadeDef struct {
	length int64
	kind   byte // 1 crossfade, 2 fade out, 3 fade in
}

type fadeRef struct {
	at  int64 // start of the clip it opens, or end of the clip it closes
	def fadeDef
}

func extractFades(d []byte, top []*pblock) []fadeDef {
	var out []fadeDef
	for _, b := range findByCT(top, 0x262F) {
		f := fadeDef{}
		// an empty name, then one byte and per-value sizes: high nibble of +7 = bytes of the length,
		// low nibble = bytes of a second length; values start at +10, the kind follows them
		if p := b.off; b.size >= 14 && p+20 < len(d) && rd4(d, p+2) == 0 {
			n, m := int(d[p+7]>>4), int(d[p+7]&15)
			if n <= 4 && m <= 4 {
				for k := n - 1; k >= 0; k-- {
					f.length = f.length<<8 | int64(d[p+10+k])
				}
				if k := p + 10 + n + m; k < b.off+b.size {
					f.kind = d[k]
				}
			}
		}
		out = append(out, f)
	}
	return out
}

// applyFades sets clip fades. A crossfade becomes two short fades: FL has no crossfade between two
// playlist clips on one track, and the join only has to be click-free.
func applyFades(c []AudioClip, f []fadeRef, short int64) {
	for _, x := range f {
		if x.def.length <= 0 {
			continue
		}
		for i := range c {
			switch {
			case x.def.kind == 3 && c[i].Start == x.at:
				c[i].FadeIn = min(x.def.length, c[i].Length)
			case x.def.kind == 2 && c[i].Start+c[i].Length == x.at:
				c[i].FadeOut = min(x.def.length, c[i].Length)
			case x.def.kind == 1 && c[i].Start == x.at:
				c[i].FadeIn = min(short, c[i].Length/2)
			case x.def.kind == 1 && c[i].Start+c[i].Length <= x.at && x.at-c[i].Start-c[i].Length < 40*short:
				c[i].FadeOut = min(short, c[i].Length/2)
			}
		}
	}
	for i := range c {
		if c[i].FadeIn+c[i].FadeOut > c[i].Length {
			c[i].FadeOut = c[i].Length - c[i].FadeIn
		}
	}
}

type clipReader struct {
	d         []byte
	regs      map[int]ptRegion
	files     []string
	groups    []ptGroup
	fades     bool
	sr        int
	tempo     []TempoEvent
	fadeDefs  []fadeDef
	gainLists []autoList
	Missing   int // group placements that could not be opened
}

// tickSample converts a musical position to samples along the session's tempo map.
func (r *clipReader) tickSample(t uint64) int64 {
	bpm, at, sec := 120.0, uint64(0), 0.0
	for i, e := range r.tempo {
		if i == 0 {
			bpm = e.BPM
		}
		if e.Ticks > t {
			break
		}
		sec += float64(e.Ticks-at) / TicksPerBeat * 60 / bpm
		bpm, at = e.BPM, e.Ticks
	}
	sec += float64(t-at) / TicksPerBeat * 60 / bpm
	return int64(math.Round(sec * float64(r.sr)))
}

// read returns the clips of one playlist (0x1052) with groups opened up.
func (r *clipReader) read(list *pblock, depth int) []AudioClip {
	d := r.d
	var out []AudioClip
	var fadeAt []int64
	var fades []fadeRef
	for _, pl := range list.kids {
		if pl.ct != 0x1050 {
			continue
		}
		for _, ref := range pl.kids {
			if ref.ct != 0x104F || ref.off+20 > len(d) {
				continue
			}
			j := ref.off + 4
			ri := rd4(d, j)
			start := int64(rd5(d, j+5))
			if depth == 0 && start >= int64(zeroTicks) {
				// a track on musical time: the position is in ticks, not samples
				start = r.tickSample(uint64(start) - uint64(zeroTicks))
			} else if start >= int64(zeroTicks) {
				start -= int64(zeroTicks)
			} else if int64(zeroTicks)-start < int64(zeroTicks)/2 {
				start -= int64(zeroTicks) // slightly before the group's origin
			}
			kind := d[j+13]
			if kind < 1 || kind > 3 {
				continue
			}
			// Placement blocks are 48 bytes in Pro Tools 12 and 49 in 2022.x; both carry a
			// fade flag at byte 46.
			modern := pl.size >= 48
			isFade := modern && d[pl.off+46] == 0x01
			if isFade {
				fadeAt = append(fadeAt, start)
				if ri >= 0 && ri < len(r.fadeDefs) {
					fades = append(fades, fadeRef{start, r.fadeDefs[ri]})
				}
				if !r.fades {
					continue
				}
			}
			if sp := pl.off + pl.size - 1; !modern && sp < len(d) && d[sp] == 0x01 {
				continue
			}
			muted := d[ref.off+2]&1 == 1
			if len(r.groups) > 0 && ref.size >= 24 && rd4(d, ref.off+20) == 1 {
				if ri < 0 || ri >= len(r.groups) || r.groups[ri].list == nil || depth > 8 {
					r.Missing++
					continue
				}
				g := r.groups[ri]
				for _, c := range r.read(g.list, depth+1) {
					s, e := c.Start-g.off, c.Start-g.off+c.Length
					if s < 0 {
						c.FadeIn = 0
					}
					if e > g.length {
						c.FadeOut = 0
					}
					cut := int64(0)
					if s < 0 {
						cut = -s
						s = 0
					}
					if e > g.length {
						e = g.length
					}
					if e <= s {
						continue
					}
					c.Start, c.Length, c.SrcOffset = start+s, e-s, c.SrcOffset+cut
					c.Kind, c.Muted = kind, c.Muted || muted
					out = append(out, c)
				}
				continue
			}
			reg, ok := r.regs[ri]
			if !ok {
				continue
			}
			file := ""
			if reg.fileIndex >= 0 && reg.fileIndex < len(r.files) {
				file = r.files[reg.fileIndex]
			}
			out = append(out, AudioClip{RegionName: reg.name, File: file, Start: start,
				Length: reg.length, SrcOffset: reg.srcOffset, Kind: kind, Fade: isFade, Muted: muted,
				Gain: clipGain(r.gainLists, reg.gainIndex, reg.srcOffset), Pitch: reg.pitch})
		}
	}
	applyFades(out, fades, int64(r.sr)/200)
	sort.SliceStable(out, func(a, b int) bool { return out[a].Start < out[b].Start })
	if depth > 0 {
		out, _ = resolveOverlaps(out, r.sr)
	}
	if !r.fades {
		// A crossfade is a separate piece between two clips. It is not copied, so let the
		// clip before it run on up to the next one instead of leaving a small hole.
		for _, f := range fadeAt {
			for i := 0; i+1 < len(out); i++ {
				end, nxt := out[i].Start+out[i].Length, out[i+1].Start
				if nxt > end && nxt-end < int64(r.sr)/5 && f >= end-1 && f < nxt {
					out[i].Length += nxt - end
				}
			}
		}
	}
	return out
}

var nameNumRe = regexp.MustCompile(`\d{2,3}`)

// GuessTempo checks whether the clips sit on the session tempo's bars. If they do not, it
// looks for the whole-number tempo on whose bars at least 60% of them start. Several tempos can
// fit (83/166): one that is written in a file name wins, then the slowest.
func (a *PTXAudio) GuessTempo(session float64) (float64, bool) {
	var pos []float64
	for _, l := range a.Lines {
		for _, c := range l.Clips {
			if c.Start > int64(a.SampleRate) && !l.Inactive && !c.Muted {
				pos = append(pos, float64(c.Start)/float64(a.SampleRate))
			}
		}
	}
	if len(pos) < 6 {
		return session, false
	}
	share := func(bpm float64) float64 {
		bar := 240 / bpm
		n := 0
		for _, p := range pos {
			if math.Abs(p-math.Round(p/bar)*bar) < 0.003 {
				n++
			}
		}
		return float64(n) / float64(len(pos))
	}
	if share(session) >= 0.4 {
		return session, false
	}
	inName := map[int]bool{}
	for _, f := range a.RegisteredFiles {
		for _, part := range strings.FieldsFunc(f, func(r rune) bool { return strings.ContainsRune("_ -.()", r) }) {
			if m := nameNumRe.FindString(part); m == part {
				n, _ := strconv.Atoi(m)
				inName[n] = true
			}
		}
	}
	best, bestScore := 0, 0.0
	for b := 60; b <= 200; b++ {
		s := share(float64(b))
		if s < 0.6 {
			continue
		}
		if inName[b] {
			s += 1
		}
		if s > bestScore+1e-9 {
			best, bestScore = b, s
		}
	}
	if best == 0 {
		return session, false
	}
	return float64(best), true
}
