package convert

import (
	"math"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

func TestNotes(t *testing.T) {
	// 125 BPM, 96 ticks: a tick is 240 samples
	p := &flp.Project{BPM: 125, PPQ: 96, Channels: map[int]*flp.Channel{1: {Name: "Kick", Root: 60}}, Tracks: map[int]flp.PlaylistTrack{},
		Notes: map[int][]flp.Note{1: {{Channel: 1, Key: 60, Start: 0, Length: 10, Velocity: 1}, {Channel: 1, Key: 60, Start: 96, Length: 24, Velocity: .5}, {Channel: 1, Key: 72, Start: 192, Length: 24, Velocity: 1}}},
		Pats:  []flp.Pat{{Pattern: 1, Track: 1, Start: 100, From: 50, To: 250}, {Pattern: 1, Track: 2, Start: 400, From: 0, To: 90, Muted: true}, {Pattern: 1, Track: 2, Start: 500, From: 0, To: 90}}}
	l := parts(p)
	if len(l) != 1 || len(l[0].notes) != 3 || l[0].notes[0].at != 146 || l[0].notes[1].at != 242 || l[0].notes[2].at != 500 {
		t.Fatalf("%+v", l[0])
	}
	one := &wav.Sound{Rate: 48000, Channels: 1, Data: make([]float32, 9600)}
	for i := range one.Data {
		one.Data[i] = .5
	}
	length := func(s *wav.Sound, at int) (n int) {
		for i := at * 240; i < len(s.Data) && math.Abs(float64(s.Data[i])) > .05; i++ {
			n++
		}
		return n
	}
	s := playSample(p, l[0], l, one)
	if a, b := s.Data[146*240+100], s.Data[242*240+100]; math.Abs(float64(a)-.25) > 1e-3 || math.Abs(float64(b)-.5) > 1e-3 {
		t.Fatal("velocity", a, b)
	}
	// without an envelope the sample plays to its end, an octave up it lasts half as long
	if a, b, c := length(s, 146), length(s, 242), length(s, 500); a != 9600 || math.Abs(float64(b-4800)) > 40 || c != 9600 {
		t.Fatal("lengths", a, b, c)
	}
	if it := heard(p, l[0], s, 7); len(it) != 2 || it[0].Name != "Pattern 1" || math.Abs(it[1].Start-500*.005) > 1e-4 || math.Abs(it[1].Length-.45) > 1e-3 {
		t.Fatalf("%+v", it)
	}
	// with one held to the end of the note, it stops there
	p.Channels[1].Env = flp.Envelope{On: true, Delay: 100, Attack: 100, Hold: 65536, Decay: 100, Release: 100}
	if n := length(playSample(p, l[0], l, one), 500); n < 2400 || n > 2500 {
		t.Fatal("note end", n)
	}
	// a slide
	path := slidePath(p.Channels[1], played{at: 0, end: 96}, []played{{Note: flp.Note{Key: 72}, at: 48, end: 96}}, 0)
	if path(0) != 0 || path(48) != 0 || path(72) != 600 || path(200) != 1200 {
		t.Fatal("slide", path(0), path(72), path(200))
	}
	// cut itself
	p.Channels[1].Env, p.Channels[1].Cut, p.Channels[1].CutBy = flp.Envelope{}, 1, 1
	long := &wav.Sound{Rate: 48000, Channels: 1, Data: make([]float32, 480000)}
	for i := range long.Data {
		long.Data[i] = .5
	}
	if s := playSample(p, l[0], l, long); math.Abs(float64(s.Data[242*240+1000])-.5) > 1e-3 {
		t.Fatal("not cut", s.Data[242*240+1000])
	}
}
