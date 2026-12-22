package convert

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// A session goes to FL Studio and comes back: the same clips play the same sound at the same time.
func TestThereAndBack(t *testing.T) {
	dir := t.TempDir()
	flpPath := demoFLP(t, dir)
	in := filepath.Join(dir, "Song.ptx")
	out, text, err := ToPTX(flpPath, "", "", dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ptx.ReadPTXAudio(out)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := ptx.ReadPTXAudio(in)
	if len(a.Lines) != len(b.Lines) || len(a.Lines) != 4 {
		t.Fatal(len(a.Lines), text)
	}
	near := func(x, y int64) bool { return x-y < 300 && y-x < 300 } // FL Studio's ticks are 219 samples here
	for i, l := range b.Lines {
		m := a.Lines[i]
		if m.Name != l.Name || len(m.Clips) != len(l.Clips) {
			t.Fatalf("%+v\n%+v\n%s", l, m, text)
		}
		for k, c := range l.Clips {
			d := m.Clips[k]
			if d.File != c.File || !near(d.Start, c.Start) || !near(d.Length, c.Length) || !near(d.Start-d.SrcOffset, c.Start-c.SrcOffset) {
				t.Fatalf("%+v\n%+v", c, d)
			}
			if e := (d.Start - d.SrcOffset) - (c.Start - c.SrcOffset); e > 2 || e < -2 {
				t.Errorf("%s: the sound itself is %d samples off", c.RegionName, e)
			}
		}
		o, q := a.Mixer.Tracks[i*3/4].Outputs[0], b.Mixer.Tracks[i*3/4].Outputs[0]
		if math.Abs(o.DB-q.DB) > .15 || o.Muted != q.Muted {
			t.Errorf("%s: %+v %+v", l.Name, o, q)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(out), "Audio Files", "voice.wav"))
	if i := strings.Index(string(raw), "umid"); i < 0 || len(raw) != i+32 {
		t.Error("the sound has no number")
	}
	if !strings.Contains(text, "3 tracks, 4 clips") {
		t.Error(text)
	}
	if out2, _, err := ToPTX(flpPath, "", "", dir, nil); err != nil || out2 == out {
		t.Fatal("over the first one", err)
	}
}

// demoFLP makes a session, with its sounds, and the FL Studio project FLPTX makes of it.
func demoFLP(t *testing.T, dir string) string {
	audio := filepath.Join(dir, "Audio Files")
	os.MkdirAll(audio, 0o755)
	ns := ptx.NewSession{Name: "Song", Folder: dir, BPM: 137}
	for i, n := range []string{"beat", "voice"} {
		d := make([]float32, 48000*20*(2-i))
		for k := range d {
			d[k] = float32(.3 * math.Sin(float64(k)*.01*float64(i+1)))
		}
		p := filepath.Join(audio, n+".wav")
		if err := wav.Write24(p, 48000, 2-i, d); err != nil {
			t.Fatal(err)
		}
		ns.Files = append(ns.Files, ptx.NewFile{Name: n + ".wav", Rate: 48000, Channels: 2 - i, Bits: 24, Frames: 48000 * 20, DataAt: 44, Time: time.Now()})
	}
	ns.Tracks = []ptx.NewTrack{
		{Name: "Beat", Stereo: true, Clips: []ptx.NewClip{{File: 0, Length: 48000 * 20}}},
		{Name: "Lead", DB: -4, Clips: []ptx.NewClip{{File: 1, Start: 48000, Offset: 5000, Length: 96000}, {File: 1, Start: 200000, Length: 50000}}},
		{Name: "Double", Muted: true, Clips: []ptx.NewClip{{File: 1, Start: 300000, Offset: 100000, Length: 40000}}},
	}
	in := filepath.Join(dir, "Song.ptx")
	if err := ptx.WriteSession(in, ns); err != nil {
		t.Fatal(err)
	}
	s := Defaults()
	s.Mixer = true
	r := Run(Job{PTX: in, Folder: dir, AudioDir: audio, Out: filepath.Join(dir, "Song.flp")}, s, nil)
	if r.Flp == "" {
		t.Fatal(r.Text)
	}
	return r.Flp
}
