package flp

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

func TestFaderEnvelopes(t *testing.T) {
	m := &ptx.Mixer{Tracks: []ptx.MixTrack{
		{Name: "Master Fader", Outputs: []ptx.Output{{Bus: "Out 1-2", Target: -1}}, Volume: ptx.Envelope{{At: 0, DB: 0}, {At: 100, DB: -6}}},
		{Name: "Bus", Outputs: []ptx.Output{{Bus: "Out 1-2", Target: -1, DB: -2}}, Volume: ptx.Envelope{{At: 0, DB: -2}, {At: 100, DB: -4}}},
		{Name: "Vox", Outputs: []ptx.Output{{Bus: "Bus", Target: 1}}},
		{Name: "Click", Outputs: []ptx.Output{{Bus: "Phones", Target: -1}}},
	}}
	e := faderEnvelopes(m, []ptx.AudioLine{{Name: "Vox"}, {Name: "Click"}})
	if v := e[0].At(100); math.Abs(v+8) > 1e-9 {
		t.Errorf("Vox at the end: %v dB, want -8 (bus -2, master -6)", v)
	}
	if e[1] != nil {
		t.Error("the click is not under the master fader")
	}
}

func TestRenderClip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.wav")
	d := make([]float32, 1000)
	for i := range d {
		d[i] = 0.5
	}
	wav.WriteFloat(src, 48000, 1, d)
	r := newRenderer(filepath.Join(dir, "out"))
	c := ptx.AudioClip{SrcOffset: 100, Length: 400, Gain: ptx.Envelope{{At: 100, DB: -6.0206}}}
	p, ok := r.clip(src, c, nil)
	s, err := wav.Read(p)
	if !ok || err != nil || s.Frames() != 400 || math.Abs(float64(s.Data[0])-0.25) > 1e-4 {
		t.Fatal(ok, err, s)
	}
	if _, ok := r.clip(src, ptx.AudioClip{Length: 10}, nil); ok {
		t.Error("a clip without gain needs no copy")
	}
}
