package stems

import (
	"math"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

func TestWay(t *testing.T) {
	m := &ptx.Mixer{Tracks: []ptx.MixTrack{
		{Name: "Vox", Outputs: []ptx.Output{{Target: 1, DB: -3}}},
		{Name: "Bus", Outputs: []ptx.Output{{Target: -1, Bus: "Out 1-2", DB: -2}}},
		{Name: "Master Fader", Outputs: []ptx.Output{{Target: -1, Bus: "Out 1-2", DB: -1}}},
		{Name: "Muted", Outputs: []ptx.Output{{Target: 1, Muted: true}}},
	}}
	if db, muted, hw := way(m, 0); db != -6 || muted || hw != "Out 1-2" {
		t.Fatal(db, muted, hw)
	}
	if _, muted, _ := way(m, 3); !muted {
		t.Fatal("a muted track plays")
	}
	l, r := panGains(0)
	if math.Abs(l-math.Sqrt(0.5)) > 1e-9 || math.Abs(r-l) > 1e-9 {
		t.Fatal("centre", l, r)
	}
	if l, r := panGains(-100); l != 1 || r > 1e-12 {
		t.Fatal("left", l, r)
	}
}
