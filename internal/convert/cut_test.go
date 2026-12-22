package convert

import (
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/mp3"
)

// Lengths read in real projects: three phone recordings (AAC, 48 kHz) and three MP3 files (44.1 kHz), 130 BPM.
func TestPickCut(t *testing.T) {
	tick := 60. / 130 / 96
	aac := func(n int) *mp3.Decoded {
		n *= 1024
		return &mp3.Decoded{Rate: 48000, Cuts: []mp3.Cut{{Last: n}, {First: 1024, Last: n}, {First: 2112, Last: n}}}
	}
	old := func(n int) *mp3.Decoded {
		n *= 1152
		return &mp3.Decoded{Rate: 44100, Cuts: []mp3.Cut{{First: 1105, Last: n - 600}, {Last: n, Lead: 1152}, {Last: n}}}
	}
	for _, c := range []struct {
		m     *mp3.Decoded
		ticks float64
	}{{aac(1543), 6838}, {aac(1667), 7388}, {aac(2967), 13156}, {old(8558), 46500}, {old(7077), 38453}, {old(3254), 17681}} {
		p := &flp.Project{BPM: 130, PPQ: 96, Items: []flp.Item{{Length: 5 * tick}, {Offset: 100 * tick, Length: (c.ticks - 100) * tick}}}
		if got, _ := pickCut(c.m, p, []int{0, 1}); got != c.m.Cuts[2] {
			t.Error(c.ticks, got)
		}
		if got, _ := pickCut(c.m, p, []int{0}); got != c.m.Cuts[0] {
			t.Error("without a clip to the end", got)
		}
	}
}
