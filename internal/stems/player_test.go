package stems

import (
	"encoding/base64"
	"math"
	"path/filepath"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// ramp is a mono source whose sample i is i/1000.
func ramp(n int) *source {
	s := &source{ch: 1, frames: int64(n), mem: make([]int16, n), amp: 1, names: []string{"a.wav"}, files: []*wav.File{{}}}
	for i := range s.mem {
		s.mem[i] = int16(math.Round(float64(i) / 1000 * 32767))
	}
	return s
}

func newPlayer(end int64, ts ...*ptrack) *Player {
	return &Player{rate: 48000, end: end, master: 1, tracks: ts, srcs: []*source{ramp(1000)}, blocks: map[blockKey]*block{}}
}

func clip(start, n, off int64) PlayerClip {
	return PlayerClip{Start: start, Len: n, Off: off, Env: -1, Side: -1}
}

func near(t *testing.T, what string, got float32, want float64) {
	t.Helper()
	if math.Abs(float64(got)-want) > 1e-3 {
		t.Fatalf("%s: %v, want %v", what, got, want)
	}
}

func TestMixClips(t *testing.T) {
	c := math.Sqrt(0.5) // centre
	a := &ptrack{clips: []PlayerClip{clip(100, 200, 300)}}
	b := &ptrack{clips: []PlayerClip{clip(150, 10, 500)}}
	p := newPlayer(2000, a, b)
	got := p.mix(90, 100, nil)
	near(t, "before the clip", got[2*9], 0)
	near(t, "first sample", got[2*10], .300*c)
	near(t, "both tracks", got[2*60+1], (.350+.500)*c)
	near(t, "second track over", got[2*70], .360*c)
	p.Set(1, false, true, 0, 0)
	near(t, "solo", p.mix(150, 1, nil)[0], .5*c)
	p.Set(1, true, true, 0, 0)
	near(t, "muted solo", p.mix(150, 1, nil)[0], 0)
	p.Set(1, true, false, 0, 0)
	p.Set(0, false, false, 6.0206, -100)
	got = p.mix(100, 1, nil)
	near(t, "volume and pan, left", got[0], .6)
	near(t, "volume and pan, right", got[1], 0)
}

func TestEditsKeepTheSound(t *testing.T) {
	whole, cut := clip(0, 1000, 0), []PlayerClip{clip(0, 400, 0), clip(400, 600, 400)}
	p := newPlayer(1000, &ptrack{clips: []PlayerClip{whole}})
	want := p.mix(0, 1000, nil)
	p.view.Length = 1000
	p.SetClips(0, cut)
	for i, v := range p.mix(0, 1000, nil) {
		if v != want[i] {
			t.Fatalf("a cut changed sample %d: %v, want %v", i, v, want[i])
		}
	}
	// a clip longer than its audio is silent past the end, and gain and fades apply
	x := clip(0, 1200, 0)
	x.Gain, x.In = -6.0206, 800
	p.SetClips(0, []PlayerClip{x})
	got := p.mix(0, 1200, nil)
	near(t, "half of the fade", got[2*400], .400*.5*math.Sin(math.Pi/4)*math.Sqrt(.5))
	near(t, "after the fade", got[2*900], .900*.5*math.Sqrt(.5))
	near(t, "past the end", got[2*1100], 0)
	if p.end != 1200+48000 {
		t.Fatal("end", p.end)
	}
	lv, _ := base64.StdEncoding.DecodeString(p.Chunk(0, 1000).Levels)
	if len(lv) != levelSteps || lv[3] < lv[0] {
		t.Fatal("levels", lv)
	}
}

func TestPlayerBounce(t *testing.T) {
	p := newPlayer(1000, &ptrack{clips: []PlayerClip{clip(0, 1000, 0)}}, &ptrack{clips: []PlayerClip{clip(0, 1000, 0)}, mute: true})
	out := filepath.Join(t.TempDir(), "m.wav")
	if err := p.Bounce(out, 500, 600, nil); err != nil {
		t.Fatal(err)
	}
	s, err := wav.Read(out)
	if err != nil || s.Frames() != 100 || s.Channels != 2 {
		t.Fatal(err)
	}
	near(t, "a part", s.Data[0], .5*math.Sqrt(.5))
	p.Set(1, false, false, 0, 0) // both: louder than full scale, turned down to -1 dB
	p.Bounce(out, 0, 0, nil)
	s, _ = wav.Read(out)
	near(t, "ceiling", s.Data[2*999], math.Pow(10, -1.0/20))
}

func TestApplyTo(t *testing.T) {
	c := clip(1000, 200, 300)
	c.Gain, c.Name = -3, "take"
	p := newPlayer(2000, &ptrack{name: "Lead", clips: []PlayerClip{c}, vol: 2, mute: true, mute0: true},
		&ptrack{name: "Unused takes 1", take: true, clips: []PlayerClip{c}}, &ptrack{name: "Unused takes 2", take: true, mute: true, clips: []PlayerClip{c}})
	au := &ptx.PTXAudio{Lines: []ptx.AudioLine{{Name: "Lead"}, {Name: "old", Inactive: true}},
		Mixer: &ptx.Mixer{Tracks: []ptx.MixTrack{{Name: "Lead", Outputs: []ptx.Output{{DB: -5}}}}}}
	p.ApplyTo(au)
	if len(au.Lines) != 3 || au.Lines[1].Name != "Unused takes 1" || !au.Lines[2].Inactive {
		t.Fatalf("%+v", au.Lines)
	}
	x := au.Lines[0].Clips[0]
	if x.File != "a.wav" || x.Start != 1000 || x.Length != 200 || x.SrcOffset != 300 || x.Gain.At(300) != -3 {
		t.Fatalf("%+v", x)
	}
	if o := au.Mixer.Tracks[0].Outputs[0]; o.DB != -3 || o.Muted {
		t.Fatalf("%+v", o)
	}
}

func TestOpenPartOfAFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x.wav")
	d := make([]float32, 600)
	for i := range d {
		d[i] = float32(i) / 600
	}
	if err := wav.Write24(f, 48000, 2, d); err != nil {
		t.Fatal(err)
	}
	w, err := wav.Open(f)
	if err != nil || w.Frames != 300 || w.Channels != 2 {
		t.Fatal(w, err)
	}
	got, err := w.Read(290, 50)
	if err != nil || len(got) != 20 {
		t.Fatal(len(got), err)
	}
	near(t, "sample", got[0], 580.0/600)
}

func TestBuses(t *testing.T) {
	m := &ptx.Mixer{Tracks: []ptx.MixTrack{
		{Name: "Vox", Outputs: []ptx.Output{{Target: 1}}},
		{Name: "Bus", Outputs: []ptx.Output{{Target: -1, Bus: "Out 1-2", DB: -2}}},
		{Name: "Master", Outputs: []ptx.Output{{Target: -1, Bus: "Out 1-2"}}},
	}}
	r := route(m, 0)
	if len(r) != 3 || r[1] != 1 || r[2] != 2 {
		t.Fatal(r)
	}
	p := newPlayer(1000, &ptrack{name: "Vox", mix: 0, route: r[1:], clips: []PlayerClip{clip(0, 1000, 0)}})
	p.bus = make([]bus, 3)
	p.SetBus(1, false, -6.0206)
	near(t, "bus volume", p.mix(500, 1, nil)[0], .25*math.Sqrt(.5))
	au := &ptx.PTXAudio{Mixer: m}
	p.ApplyTo(au)
	near(t, "bus in FL", float32(m.Tracks[1].Outputs[0].DB), -8.0206)
	p.SetBus(2, true, 0)
	near(t, "master muted", p.mix(500, 1, nil)[0], 0)
}
