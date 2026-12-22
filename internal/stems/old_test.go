package stems

import (
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

func TestOldTakes(t *testing.T) {
	c := func(f string, start, n, off int64) ptx.AudioClip {
		return ptx.AudioClip{RegionName: f, File: f, Start: start, Length: n, SrcOffset: off}
	}
	l := func(name string, old bool, ch int, cs ...ptx.AudioClip) ptx.AudioLine {
		return ptx.AudioLine{Name: name, Inactive: old, Channel: ch, Clips: cs}
	}
	au := &ptx.PTXAudio{Lines: []ptx.AudioLine{
		l("Lead", false, 0, c("a", 0, 100, 0)),
		l("Lead.01", true, 0, c("A", 0, 100, 0), c("b", 100, 50, 10), c("d", 110, 50, 0)),
		l("Lead.02", true, 0, c("b", 140, 60, 50)), // the rest of the same take
		l("Lead.03", true, 0, c("b", 900, 50, 10)), // somewhere else
		l("Back.01", true, 0, c("x.L", 5, 9, 0)),
		l("Back.01", true, 1, c("x.R", 5, 9, 0)),
	}}
	got := oldTakes(au)
	if len(got) != 3 || got[0].name != "Back old 1" || len(got[0].lines) != 2 || got[1].of != "Lead" || got[2].name != "Lead old 2" {
		t.Fatalf("%+v", got)
	}
	if x := got[1].lines[0].Clips; len(x) != 2 || x[0].Start != 100 || x[0].Length != 100 || x[0].SrcOffset != 10 || x[1].Start != 900 {
		t.Fatalf("%+v", x)
	}
	if !au.Lines[1].Inactive {
		t.Fatal("the session was changed")
	}
}
