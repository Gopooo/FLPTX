package ptx

import (
	"encoding/binary"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// StretchedFile is an audio file that Elastic Audio plays at another speed than recorded.
type StretchedFile struct {
	File    string
	Ratio   float64 // timeline length over source length
	FileBPM float64 // tempo read from the file name, 0 if none
	Clips   int
}

var bpmInName = regexp.MustCompile(`(?i)(\d{2,3}(?:[.,]\d+)?)\s*-?\s*bpm`)

// fileBPM reads a tempo written in a file name ("Beat - 150BPM.wav", "beat 92 bpm").
func fileBPM(name string) float64 {
	m := bpmInName.FindStringSubmatch(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	if m == nil {
		return 0
	}
	v, _ := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
	if v < 40 || v > 300 {
		return 0
	}
	return v
}

// srcSpan converts a length on the timeline into source samples.
func (c AudioClip) srcSpan(timeline int64) int64 {
	if c.Stretch <= 0 {
		return timeline
	}
	return int64(math.Round(float64(timeline) / c.Stretch))
}

// SrcSpan is the length of source audio the clip plays.
func (c AudioClip) SrcSpan() int64 { return c.srcSpan(c.Length) }

// applyElastic finds files that Elastic Audio plays faster or slower than recorded and
// stretches their clips. Clips must still have their full region length (before overlaps are
// cut).
//
// Pro Tools keeps a tick-based clip on its bar when the tempo changes, and Elastic Audio
// stretches it to fit; the session stores the source length and the new position only. The
// evidence is in the arrangement: two clips that play consecutive parts of a file, one right
// after the other in the source, sit further apart or closer together on the timeline than
// their source length. A file counts as stretched when every such pair agrees on the ratio,
// and either there are two pairs or the tempo in the file name gives the same ratio.
func applyElastic(lines []AudioLine, tempo []TempoEvent, sr int) []StretchedFile {
	if len(tempo) != 1 || tempo[0].BPM <= 0 {
		return nil // a single tempo only: with tempo changes the ratio varies along the song
	}
	ratios := map[string][]float64{}
	for _, l := range lines {
		cs := append([]AudioClip(nil), l.Clips...)
		sort.SliceStable(cs, func(a, b int) bool { return cs[a].Start < cs[b].Start })
		for i := 0; i+1 < len(cs); i++ {
			a, b := cs[i], cs[i+1]
			if a.File == "" || a.File != b.File {
				continue
			}
			ds := b.SrcOffset - a.SrcOffset
			if ds < int64(sr) || absI(ds-a.Length) > int64(sr)/500 {
				continue // not the next part of the file
			}
			ratios[a.File] = append(ratios[a.File], float64(b.Start-a.Start)/float64(ds))
		}
	}
	var out []StretchedFile
	for f, rs := range ratios {
		sort.Float64s(rs)
		r := rs[len(rs)/2]
		if math.Abs(r-1) < 0.003 || r < 0.75 || r > 1.33 || rs[len(rs)-1]-rs[0] > 0.002 {
			continue
		}
		fb := fileBPM(f)
		if fb > 0 {
			if named := fb / tempo[0].BPM; math.Abs(named-r) < 0.003 {
				r = named // exact
			} else {
				fb = 0
			}
		}
		if len(rs) < 2 && fb == 0 {
			continue
		}
		out = append(out, StretchedFile{File: f, Ratio: r, FileBPM: fb})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].File < out[b].File })
	for k := range out {
		for i := range lines {
			for j := range lines[i].Clips {
				c := &lines[i].Clips[j]
				if c.File == out[k].File {
					c.Stretch = out[k].Ratio
					c.Length = int64(math.Round(float64(c.Length) * out[k].Ratio))
					out[k].Clips++
				}
			}
		}
	}
	return out
}

func absI(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// regionPitch reads a clip's Elastic Audio pitch shift. Each region stores two floats (1.0
// on every clip seen so far), then the shift in semitones and, it seems, in cents (both
// int32), then 0xff. Verified on a session with a beat lowered by 4 semitones.
func regionPitch(blk []byte) float64 {
	for i := 0; i+17 <= len(blk); i++ {
		if blk[i+16] != 0xff {
			continue
		}
		a := math.Float32frombits(binary.LittleEndian.Uint32(blk[i:]))
		b := math.Float32frombits(binary.LittleEndian.Uint32(blk[i+4:]))
		if a != 1 || b != 1 {
			continue
		}
		st := int32(binary.LittleEndian.Uint32(blk[i+8:]))
		ct := int32(binary.LittleEndian.Uint32(blk[i+12:]))
		if st < -48 || st > 48 || ct < -100 || ct > 100 {
			return 0
		}
		return float64(st) + float64(ct)/100
	}
	return 0
}
