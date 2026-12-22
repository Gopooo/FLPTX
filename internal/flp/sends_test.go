package flp

import (
	"math"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

func TestAutomatedSendThroughBus(t *testing.T) {
	// Vox -> Bus; Bus sends to Delay at -20 dB, muted except from 1000 to 2000
	mute := ptx.Envelope{{At: 0, DB: 1}, {At: 1000, DB: 0}, {At: 2000, DB: 1}}
	m := &ptx.Mixer{Tracks: []ptx.MixTrack{
		{Name: "Vox", Plugins: []ptx.Plugin{{Code: "Jptr"}}, Outputs: []ptx.Output{{Target: 1, DB: -3}}},
		{Name: "Bus", Outputs: []ptx.Output{{Target: -1, Bus: "Out"}, {Target: 2, Bus: "Delay", DB: -20, Muted: true, MuteAuto: mute}}},
		{Name: "Delay", Outputs: []ptx.Output{{Target: -1, Bus: "Out"}}},
	}}
	lines := []ptx.AudioLine{{Name: "Vox", Clips: []ptx.AudioClip{{File: "a.wav", Start: 500, Length: 3000, SrcOffset: 100}}}}
	nm, out, rep := splitAutomatedSends(m, lines, 48000)
	if len(rep) != 1 || len(out) != 2 || out[1].Name != "Vox > Delay" {
		t.Fatalf("%v %+v", rep, out)
	}
	c := out[1].Clips
	if len(c) != 1 || c[0].Start != 1000 || c[0].Length != 2500 || c[0].SrcOffset != 600 {
		t.Fatalf("copy %+v", c)
	}
	if !nm.Tracks[1].Outputs[1].Muted || nm.Tracks[1].Outputs[1].MuteAuto != nil || m.Tracks[1].Outputs[1].MuteAuto == nil {
		t.Fatal("the bus's own send must be off, in the copy of the mixer only")
	}
	// mirrors: Vox > Delay (Vox's effects, Vox's fader) -> Bus > Delay (send curve) -> Delay
	var vm, bm ptx.MixTrack
	bi := -1
	for i, x := range nm.Tracks {
		switch x.Name {
		case "Vox > Delay":
			vm = x
		case "Bus > Delay":
			bm, bi = x, i
		}
	}
	if len(vm.Plugins) != 1 || vm.Outputs[0].Target != bi || vm.Outputs[0].DB != -3 {
		t.Fatalf("%+v", vm)
	}
	if bm.Name != "Bus > Delay" || bm.Outputs[0].Target != 2 || bm.Outputs[0].DB != 0 {
		t.Fatalf("%+v", bm)
	}
	if bm.Volume.At(1500) != -20 || bm.Volume.At(2500) > -143 || bm.Volume.At(999) > -143 {
		t.Fatalf("send curve %+v", bm.Volume)
	}
	// the whole level on the way: Vox fader (static, in FL) + send curve (baked)
	f := faderEnvelopes(nm, out)
	if math.Abs(f[1].At(1500)-(-20)) > 1e-9 || f[1].At(2100) > -143 {
		t.Fatalf("baked level %v / %v", f[1].At(1500), f[1].At(2100))
	}
}

func TestPanned(t *testing.T) {
	in := []float32{1, 1, 1}
	out := panned(in, 1, 0, []ptx.Envelope{{{At: 0, DB: -100}, {At: 2, DB: 100}}})
	want := []float32{1, 0, 1, 1, 0, 1}
	for i := range want {
		if math.Abs(float64(out[i]-want[i])) > 1e-6 {
			t.Fatalf("%v", out)
		}
	}
}
