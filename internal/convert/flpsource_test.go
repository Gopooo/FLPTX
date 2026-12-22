package convert

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/stems"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// A project of FL Studio opens in the player, is changed there, and goes to Pro Tools as it sounds.
func TestOpenFLP(t *testing.T) {
	dir := t.TempDir()
	flpPath := demoFLP(t, dir)
	src, err := OpenFLP(flpPath, "", filepath.Join(dir, "cache"), nil)
	if err != nil {
		t.Fatal(err)
	}
	audio := AudioDirFor(src.PTX, "")
	in, err := ptx.Inspect(src.PTX, audio)
	if err != nil || in.App != "FL Studio" || in.Path != flpPath {
		t.Fatal(err, in)
	}
	m := in.Audio.Mixer.Tracks
	if m[len(m)-1].Name != ptx.MasterTrack || m[m[0].Outputs[0].Target].Outputs[0].Target != len(m)-1 || m[len(m)-1].Outputs[0].Target >= 0 {
		t.Fatalf("%+v", m)
	}
	p, err := stems.OpenPlayer(src.PTX, audio, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := p.View()
	lead := -1
	for i, x := range v.Tracks {
		if x.Name == "Lead" {
			lead = i
		}
	}
	c := append([]stems.PlayerClip(nil), v.Tracks[lead].Clips...)
	c[1].Start, c[1].Gain, c[1].In = c[1].Start+96000, -6, 4800
	p.SetClips(lead, c)
	p.Set(lead, false, false, -3, 40)
	// a stereo sound on a mono track, next to its mono clips
	for i, x := range v.Tracks {
		if i != lead && len(x.Clips) > 0 && x.Clips[0].Side < 0 && wide(t, audio, v.Sources[x.Clips[0].Src].Key) {
			w := x.Clips[0]
			w.Start = c[len(c)-1].Start + c[len(c)-1].Len + 4800
			p.SetClips(lead, append(c, w))
			break
		}
	}
	p.SetBus(v.Tracks[lead].Mix+1, false, 0)
	mix := func(p *stems.Player) []float32 {
		o := filepath.Join(t.TempDir(), "m.wav")
		if err := p.Bounce(o, 0, 0, nil); err != nil {
			t.Fatal(err)
		}
		s, err := wav.Read(o)
		if err != nil {
			t.Fatal(err)
		}
		return s.Data
	}
	out, text, err := SaveSession(src.PTX, audio, dir, "Edited", p.ApplyTo, nil)
	if err != nil {
		t.Fatal(err)
	}
	q, err := stems.OpenPlayer(out, AudioDirFor(out, ""), nil)
	if err != nil {
		t.Fatal(err)
	}
	a, b := mix(p), mix(q)
	var worst float64
	for i := 0; i < min(len(a), len(b)); i++ {
		worst = math.Max(worst, math.Abs(float64(a[i]-b[i])))
	}
	if worst > 1e-3 || len(a) == 0 {
		t.Fatal("not the same sound: ", worst, text)
	}
	// opened again, it is not made again
	st, _ := os.Stat(src.PTX)
	again, err := OpenFLP(flpPath, "", filepath.Join(dir, "cache"), nil)
	if x, _ := os.Stat(again.PTX); err != nil || !x.ModTime().Equal(st.ModTime()) {
		t.Fatal("made again", err)
	}
}

func wide(t *testing.T, dir, key string) bool {
	w, err := wav.Open(filepath.Join(dir, strings.Trim(key, "|")))
	return err == nil && w.Channels == 2
}
