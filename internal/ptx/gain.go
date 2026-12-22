package ptx

import (
	"bytes"
	"math"
	"sort"
)

// GainPoint is one breakpoint of a volume envelope, in dB. At is a source-file position for clip
// gain and a timeline position for fader automation, in samples.
type GainPoint struct {
	At int64
	DB float64
}

// Envelope is a volume curve: linear in dB between its points, flat before the first and after
// the last.
type Envelope []GainPoint

// At returns the level at a position.
func (e Envelope) At(p int64) float64 {
	if len(e) == 0 {
		return 0
	}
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
	f := float64(p-a.At) / float64(b.At-a.At)
	if a.DB < -40 || b.DB < -40 {
		// towards silence a straight line in dB drops at once; follow a fader's travel instead
		x := math.Pow(10, a.DB/40) + (math.Pow(10, b.DB/40)-math.Pow(10, a.DB/40))*f
		return 40 * math.Log10(math.Max(x, 1e-8))
	}
	return a.DB + (b.DB-a.DB)*f
}

// Flat reports whether the curve never moves away from v.
func (e Envelope) Flat(v float64) bool {
	for _, p := range e {
		if math.Abs(p.DB-v) > 0.01 {
			return false
		}
	}
	return true
}

// autoList is one stored list of breakpoints (record 01 46 01 00): u32 size, u16 flags,
// u32 point count, u16 value type (2: i16, in tenths of a dB for levels; 4: float32), then
// one or more parts. A part is u16 pair count, an 8-byte base position, the first value, then
// (u32 position, value) pairs. Lists on the musical grid have a base of zeroTicks and their
// positions are ticks from the session start; the others are in samples. A list that was
// written over several passes has several parts: their pairs are on one time line (only the
// first part's base counts), and the first value of a later part is the level it starts from.
type autoList struct {
	base  int64
	pts   Envelope // positions from base
	size  int      // bytes used, from the record start
	valid bool
}

var autoTag = []byte{0x01, 0x46, 0x01, 0x00}

// ticks tells whether the positions are on the musical grid.
func (l autoList) ticks() bool { return l.base >= zeroTicks }

func readAutoList(d []byte, p int) autoList {
	l := autoList{}
	if p+26 > len(d) || !bytes.Equal(d[p:p+4], autoTag) {
		return l
	}
	l.size = 8 + rd4(d, p+4)
	n, typ := rd4(d, p+10), rd2(d, p+14)
	w := map[int]int{2: 2, 4: 4}[typ]
	if w == 0 || n < 1 || n > 1<<20 || p+l.size > len(d) {
		return l
	}
	end := p + l.size
	val := func(q int) float64 {
		if w == 2 {
			return float64(int16(rd2(d, q))) / 10
		}
		return float64(math.Float32frombits(uint32(rd4(d, q))))
	}
	q := p + 16
	for part, count := 0, 0; count < n; part++ {
		if q+10+w > end {
			return autoList{}
		}
		pairs := rd2(d, q)
		base := int64(rd5(d, q+2))
		if part == 0 {
			l.base = base
			l.pts = Envelope{{0, val(q + 10)}}
		}
		q += 10 + w
		count += 1 + pairs
		if q+pairs*(4+w) > end || count > n {
			return autoList{}
		}
		for k := 0; k < pairs; k++ {
			l.pts = append(l.pts, GainPoint{int64(rd4(d, q)), val(q + 4)})
			q += 4 + w
		}
	}
	sort.SliceStable(l.pts, func(a, b int) bool { return l.pts[a].At < l.pts[b].At })
	l.valid = true
	return l
}

// extractClipGain reads the clip gain lists (0x2637), in the order regions refer to them.
func extractClipGain(d []byte, top []*pblock) []autoList {
	var out []autoList
	for _, b := range findByCT(top, 0x2637) {
		for p, end := b.off+6, b.off+b.size; p+26 <= end; {
			l := readAutoList(d, p)
			if !l.valid {
				return out
			}
			out = append(out, l)
			p += l.size
		}
	}
	return out
}

// clipGain gives a region its clip gain envelope in source-file samples. The list's base is the
// source position the region had when the gain was drawn; a base on the musical grid means
// "the region start".
func clipGain(lists []autoList, idx int, src int64) Envelope {
	if idx < 0 || idx >= len(lists) || !lists[idx].valid {
		return nil
	}
	l := lists[idx]
	if l.pts.Flat(0) {
		return nil
	}
	base := l.base
	if base >= int64(zeroTicks) {
		base = src
	}
	e := make(Envelope, len(l.pts))
	for i, p := range l.pts {
		e[i] = GainPoint{base + p.At, p.DB}
	}
	return e
}
