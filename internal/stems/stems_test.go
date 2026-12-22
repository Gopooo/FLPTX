package stems

import (
	"math"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

func TestTracks(t *testing.T) {
	au := &ptx.PTXAudio{Lines: []ptx.AudioLine{
		{Name: "Beat", Clips: []ptx.AudioClip{{Length: 1}}}, {Name: "Beat", Channel: 1, Clips: []ptx.AudioClip{{Length: 1}}},
		{Name: "Lead", Clips: []ptx.AudioClip{{Length: 1}}}, {Name: "Lead", Inactive: true, Clips: []ptx.AudioClip{{Length: 1}}},
		{Name: "Ad lib", Clips: []ptx.AudioClip{{Length: 1}}},
	}}
	ts := tracks(au)
	if len(ts) != 3 || len(ts[0].lines) != 2 || len(ts[1].lines) != 1 || ts[2].name != "Ad lib" {
		t.Fatalf("%+v", ts)
	}
}

func TestFileNameAndFades(t *testing.T) {
	if n := fileName("AP_Rico x Melo_[HH] Crash/Drillers?"); n != "AP_Rico x Melo_ HH Crash Drillers" {
		t.Error(n)
	}
	c := ptx.AudioClip{Length: 100, FadeIn: 10, FadeOut: 20}
	if fadeGain(c, 0) != 0 || math.Abs(fadeGain(c, 50)-1) > 1e-9 || fadeGain(c, 95) >= 1 || math.Abs(fadeGain(c, 5)-math.Sin(math.Pi/4)) > 1e-9 {
		t.Error("fades")
	}
}
