package convert

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/stems"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

func TestGuessBPM(t *testing.T) {
	for n, want := range map[string]float64{"dark beat 140 BPM.mp3": 140, "x_92bpm_Cm": 92, "BPM 127.5 test": 127.5, "808 beat 2026": 0, "beat1400bpm": 0} {
		if v := GuessBPM(n); v != want {
			t.Error(n, v)
		}
	}
}

// A session is made, a take is recorded in it, it is edited, saved, opened again, packed, and sent both ways.
func TestProject(t *testing.T) {
	dir := t.TempDir()
	tone := func(n, ch int, f float64) []float32 {
		d := make([]float32, n*ch)
		for i := range d {
			d[i] = float32(.3 * math.Sin(float64(i/ch)*f*float64(1+i%ch)))
		}
		return d
	}
	beat := filepath.Join(dir, "night 140 bpm.wav")
	if err := wav.Write24(beat, 44100, 2, tone(44100*6, 2, .02)); err != nil {
		t.Fatal(err)
	}
	path, err := NewProject(dir, "My Song", 140, beat, "test")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ptx.ReadProject(path)
	if err != nil || len(p.Tracks) != 8 || p.Tracks[0].Clips[0].Length != 48000*6 || p.Tracks[1].Name != "Lead" {
		t.Fatal(err, p)
	}
	// a take
	audio := filepath.Join(dir, "My Song", "Audio Files")
	name := NextTake(p, path, "Lead")
	w, err := wav.Create(filepath.Join(audio, name), 48000, 1)
	if err != nil {
		t.Fatal(err)
	}
	take := tone(48000*3+1, 1, .05)
	for i := 0; i < len(take); i += 4800 {
		w.Write(take[i:min(len(take), i+4800)])
	}
	if s, err := wav.Read(filepath.Join(audio, name)); err == nil && s.Frames() > 48000*3+1 {
		t.Fatal("the header is ahead of the sound")
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	p.Files = append(p.Files, ptx.ProjectFile{Name: name, At: -1000, Take: true})
	if err = p.Write(path); err != nil {
		t.Fatal(err)
	}
	pl, err := stems.OpenPlayer(path, audio, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := pl.View()
	if len(v.Tracks) != 8+16 || !v.Tracks[8].Take || v.Tracks[8].Clips[0].Off != 1000 {
		t.Fatalf("%+v", v.Tracks)
	}
	src, _, err := pl.AddFile(filepath.Join(audio, name), name)
	if err != nil {
		t.Fatal(err)
	}
	pl.SetClips(1, []stems.PlayerClip{{Name: "Lead_01", Src: src, Start: 50000, Len: 90000, Off: 1000, In: 480, Gain: -3, Env: -1, Side: -1}, {Name: "Lead_01", Src: src, Start: 150000, Len: 20000, Off: 500, Env: -1, Side: -1}})
	pl.SetClips(0, append(v.Tracks[0].Clips, stems.PlayerClip{Name: "mono on stereo", Src: src, Start: 48000 * 7, Len: 20000, Env: -1, Side: -1}))
	pl.Set(1, false, false, -4, 30)
	mix := func(pl *stems.Player) []float32 {
		o := filepath.Join(t.TempDir(), "m.wav")
		if err := pl.Bounce(o, 0, 0, nil); err != nil {
			t.Fatal(err)
		}
		s, err := wav.Read(o)
		if err != nil {
			t.Fatal(err)
		}
		return s.Data
	}
	same := func(what string, a, b []float32) {
		var x float64
		for i := 0; i < min(len(a), len(b)); i++ {
			x = math.Max(x, math.Abs(float64(a[i]-b[i])))
		}
		if x > 1e-3 || len(a) == 0 || len(b) == 0 {
			t.Error(what, "does not sound the same:", x)
		}
	}
	now := mix(pl)
	for i := 0; i < 2; i++ { // saving again and again changes nothing
		pl.SaveTo(p)
		if err = p.Write(path); err != nil {
			t.Fatal(err)
		}
		if pl, err = stems.OpenPlayer(path, audio, nil); err != nil {
			t.Fatal(err)
		}
		if p, err = ptx.ReadProject(path); err != nil {
			t.Fatal(err)
		}
		same("the saved project", now, mix(pl))
	}
	if c := p.Tracks[1].Clips; len(c) != 2 || c[0].Gain != -3 || c[0].FadeIn != 480 || c[0].Offset != 1000 || p.Tracks[1].DB != -4 {
		t.Fatalf("%+v", p.Tracks[1])
	}
	if in, err := ptx.Inspect(path, audio); err != nil || len(in.Files) != 2 || in.Files[1].Usage != ptx.InUse || in.App != "FLPTX" {
		t.Fatal(err, in)
	}
	// to Pro Tools
	out, text, err := SaveSession(path, audio, dir, "To Pro Tools", pl.ApplyTo, nil)
	if err != nil {
		t.Fatal(err)
	}
	q, err := stems.OpenPlayer(out, AudioDirFor(out, ""), nil)
	if err != nil {
		t.Fatal(err)
	}
	same("the Pro Tools session", now, mix(q))
	if len(q.View().Tracks) != 2 {
		t.Error(text)
	}
	// to FL Studio
	s := Defaults()
	s.Mixer, s.AllTracks = true, true
	r := Run(Job{PTX: path, AudioDir: audio, Out: filepath.Join(dir, "x.flp"), Edit: pl.ApplyTo}, s, nil)
	if r.Flp == "" {
		t.Fatal(r.Text)
	}
	if b, err := os.ReadFile(r.Flp); err != nil || bytes.Contains(b, []byte("T\x00r\x00a\x00c\x00k\x00 \x008\x00")) || !bytes.Contains(b, []byte("L\x00e\x00a\x00d\x00")) {
		t.Error("the empty tracks are in the FL Studio project, or Lead is not", err)
	}
	// in one file and back
	z := filepath.Join(dir, "sent", "My Song.zip")
	os.MkdirAll(filepath.Dir(z), 0o755)
	if n, err := PackProject(path, z, false, func(float64) {}); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	d, err := OpenZip(z)
	if err != nil {
		t.Fatal(err)
	}
	back, err := stems.OpenPlayer(filepath.Join(d, "My Song.flptx"), filepath.Join(d, "Audio Files"), nil)
	if err != nil {
		t.Fatal(err)
	}
	same("the unpacked project", now, mix(back))
	if l, _ := os.ReadDir(filepath.Join(dir, "sent")); len(l) != 2 {
		t.Error("something was left behind", l)
	}
}

func TestImportSound(t *testing.T) {
	dir := t.TempDir()
	path, err := NewProject(dir, "S", 140, "", "test")
	if err != nil {
		t.Fatal(err)
	}
	file := func(name string, ch int) string {
		f := filepath.Join(dir, name)
		if err := wav.Write24(f, 48000, ch, make([]float32, 48000*ch)); err != nil {
			t.Fatal(err)
		}
		return f
	}
	mono, two := file("a 99bpm.wav", 1), file("b.wav", 2)
	p, _ := ptx.ReadProject(path)
	in := func(f, track string, at int64, want string, wantAt int64) {
		t.Helper()
		if err := ImportSound(p, path, f, track, at); err != nil {
			t.Fatal(err)
		}
		for _, x := range p.Tracks {
			if n := len(x.Clips); n > 0 && x.Clips[n-1].File == p.Files[len(p.Files)-1].Name {
				if x.Name != want || x.Clips[n-1].Start != wantAt {
					t.Fatal("on", x.Name, "at", x.Clips[n-1].Start)
				}
				return
			}
		}
		t.Fatal("nowhere")
	}
	in(mono, "Track 6", 96000, "Track 6", 96000) // the first sound can go anywhere
	if p.BPM != 140 {
		t.Fatal(p.BPM)
	}
	in(two, "Lead", 0, "Lead", 0)
	in(mono, "Lead", 480000, "Lead", 480000) // a mono sound on a stereo track
	in(mono, "Lead", 10, "a 99bpm", 10)      // no room
	in(two, "", 5, "Beat", 5)
	in(two, "", 5, "b", 5)
	if err := p.Write(path); err != nil {
		t.Fatal(err)
	}
	if _, err := stems.OpenPlayer(path, filepath.Join(filepath.Dir(path), "Audio Files"), nil); err != nil {
		t.Fatal(err)
	}
}
