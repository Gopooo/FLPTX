package flp

import (
	"strings"
	"unicode"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

// Track kinds, each with its colour, for the playlist, the channel rack and the mixer.
const (
	kindBeat = iota
	kindLead
	kindDouble
	kindAdlib
	kindFX
	kindTakes
)

var kinds = []struct {
	name    string
	r, g, b byte
}{
	{"Beat", 0x3D, 0x7E, 0xDB},
	{"Lead vocals", 0xE8, 0x83, 0x3A},
	{"Doubles", 0xE0, 0xC3, 0x41},
	{"Ad-libs", 0x4C, 0xB8, 0x6A},
	{"FX", 0x9B, 0x6B, 0xDB},
	{"Takes", 0x6B, 0x72, 0x80},
}

func kindRGBA(k int) []byte { c := kinds[k]; return []byte{c.r, c.g, c.b, 0} }

// trackKind guesses what a track holds from its name. Stereo tracks are the beat unless their
// name says otherwise, mono tracks are vocals.
func trackKind(name string, stereo, extra bool) int {
	if extra {
		return kindTakes
	}
	n := strings.ToLower(name)
	words := strings.FieldsFunc(n, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	word := func(ks ...string) bool {
		for _, w := range words {
			for _, k := range ks {
				if w == k || strings.HasPrefix(w, k) && len(k) >= 3 && strings.Trim(w[len(k):], "0123456789") == "" {
					return true
				}
			}
		}
		return false
	}
	has := func(ks ...string) bool {
		for _, k := range ks {
			if strings.Contains(n, k) {
				return true
			}
		}
		return false
	}
	switch {
	case has("adlib", "ad lib", "ad-lib", "adlb") || word("adl", "adlibs"):
		return kindAdlib
	case has("double", "harmon", "stack", "backing") || word("dbl", "dbls", "dub", "harm", "harms", "bgv", "bgvs", "oct"):
		return kindDouble
	case has("whoosh", "riser", "radio", "reverse", "verb", "delay", "skert", "burnout") || word("fx", "efx", "sfx"):
		return kindFX
	case stereo:
		return kindBeat
	case has("808", "kick", "snare", "hihat", "hi hat", "perc", "drum", "bass", "melod", "sample", "piano", "beat", "instr"):
		return kindBeat
	}
	return kindLead
}

// lineKinds gives every playlist line its kind. Lines that are a left/right pair are stereo.
func lineKinds(lines []ptx.AudioLine, sides []int, nRegular int) []int {
	out := make([]int, len(lines))
	for i, l := range lines {
		out[i] = trackKind(l.Name, sides[i] != 0 || l.Channel > 0, i >= nRegular)
	}
	return out
}
