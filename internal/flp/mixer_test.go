package flp

import (
	"encoding/binary"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"math"

	"bytes"
	"testing"
)

func TestMixerPlan(t *testing.T) {
	m := &ptx.Mixer{Tracks: []ptx.MixTrack{
		{Name: "Vox", Outputs: []ptx.Output{{Target: 1, DB: -6}, {Target: 2, DB: -20}, {Target: 3, DB: -10}}},
		{Name: "Bus", Outputs: []ptx.Output{{Target: -1}}},
		{Name: "Verb", Plugins: []ptx.Plugin{{Code: "ksWVRRVB", Name: "RVerb", Active: true, Params: []float64{1, 2, 3.5}}}, Outputs: []ptx.Output{{Target: 1}}},
		{Name: "Pitch", Plugins: []ptx.Plugin{{Code: "DigiPish", Active: true}}, Outputs: []ptx.Output{{Target: 1}}},
	}}
	ins, at, _ := planMixer(m, []ptx.AudioLine{{Name: "Vox"}}, 120, mixOpts{Mode: PluginsFL})
	if len(ins) != 5 || at[0] != 1 {
		t.Fatal(len(ins), at)
	}
	v := ins[1]
	if v.routes[2] != flUnity || v.routes[3] != flLevel(-20) || v.routes[4] != 0 || v.volume != flLevel(-6) {
		t.Fatal(v)
	}
	if ins[2].routes[0] != flUnity || len(ins[3].fx) != 1 {
		t.Fatal(ins[2], ins[3])
	}
	n := 0
	for _, e := range mixerEvents(ins) {
		if e.id == 236 {
			n++
		}
		if e.id == 235 && n == flInserts && bytes.Contains(e.data, []byte{1}) {
			t.Fatal("the Current insert is routed: the selected track would play twice")
		}
	}
	if n != flInserts {
		t.Fatal(n)
	}
}

func TestSSLChannelValues(t *testing.T) {
	v := make([]float64, 57)
	v[1], v[27], v[28], v[30] = 1, 20, 8.9, 2
	fx, ok := convertPlugin(ptx.Plugin{Code: "ksWVSLCH", Name: "SSLChannel", Params: v}, "Vox", false, 120)
	if !ok || len(fx) != 2 || fx[0].data[12] != 20 { // gain in tenths of a dB
		t.Fatal(ok, fx)
	}
}

func TestMergeStereoFiles(t *testing.T) {
	c := func(f string) []ptx.AudioClip { return []ptx.AudioClip{{File: f, Start: 1, Length: 9}} }
	got := mergeStereoFiles([]ptx.AudioLine{{Name: "Beat", Clips: c("b.wav")}, {Name: "Beat", Clips: c("b.wav")},
		{Name: "Keys", Clips: c("k.L.wav")}, {Name: "Keys", Clips: c("k.R.wav")}})
	if len(got) != 3 {
		t.Fatal(len(got))
	}
}

func TestFitSlotsAndNames(t *testing.T) {
	var items []slotItem
	for i := 0; i < 8; i++ {
		items = append(items, slotItem{fx: flFx{label: "real"}})
	}
	items = append(items, slotItem{fx: placeholder("A", true), off: true, hold: true},
		slotItem{fx: flFx{label: "bypassed"}, off: true}, slotItem{fx: placeholder("B", true), off: true, hold: true},
		slotItem{fx: flFx{label: "real"}})
	keep, dropped := fitSlots(items)
	if len(keep) != 10 || len(dropped) != 2 || dropped[0].fx.label != "B (not loaded)" || dropped[1].fx.label != "A (not loaded)" {
		t.Fatal(len(keep), dropped)
	}
	if keep[8].fx.label != "bypassed" || keep[9].fx.label != "real" {
		t.Fatal(keep[8].fx.label, keep[9].fx.label)
	}
}

func TestHDelayFeedback(t *testing.T) {
	nan := math.NaN()
	// the DELAY return of a session: 394.7 ms (a quarter at 152 BPM), sync 13, mix 100, feedback 50
	p := ptx.Plugin{Name: "H-Delay", Params: []float64{nan, 1, 152, 394.7368, 13, nan, 100, 50}}
	fx, ok := convertPlugin(p, "DELAY", true, 152)
	if !ok {
		t.Fatal("not converted")
	}
	v := func(i int) int32 { return int32(binary.LittleEndian.Uint32(fx[0].data[4*i:])) }
	if v(2) != 0 || v(3) != 64 || v(4) != 192 {
		t.Fatalf("dry %d feedback %d time %d", v(2), v(3), v(4))
	}
}
