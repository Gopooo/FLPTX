package convert

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

func TestCrossfade(t *testing.T) {
	dir := t.TempDir()
	flat := func(n int, v float32) []float32 {
		d := make([]float32, n)
		for i := range d {
			d[i] = v
		}
		return d
	}
	wav.Write24(filepath.Join(dir, "a.wav"), 48000, 1, flat(5000, .25))
	wav.Write24(filepath.Join(dir, "b.wav"), 48000, 1, flat(5000, .5))
	f := newSoundFolder(dir, false)
	f.files = []ptx.NewFile{{Name: "a.wav"}, {Name: "b.wav"}}
	a, b := ptx.NewClip{File: 0, Start: 0, Length: 5000}, ptx.NewClip{File: 1, Start: 4000, Length: 5000}
	if ok, _ := crossfade(&a, &b, flp.Item{}, flp.Item{FadeIn: .02}, f); ok {
		t.Fatal("no fade out: the clips just cover each other")
	}
	ok, err := crossfade(&a, &b, flp.Item{FadeOut: .02}, flp.Item{FadeIn: .02}, f)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if a.Length != 5000 || b.Start != 5000 || b.Offset != 1000 || b.Length != 4000 || f.files[0].ID == (ptx.FileID{}) {
		t.Fatalf("%+v %+v", a, b)
	}
	s, _ := wav.Read(filepath.Join(dir, "a.wav"))
	if math.Abs(float64(s.Data[3999])-.25) > 1e-4 || math.Abs(float64(s.Data[4000])-.75) > 1e-4 || len(s.Data) != 5000 {
		t.Fatal(s.Data[3999], s.Data[4000])
	}
}
