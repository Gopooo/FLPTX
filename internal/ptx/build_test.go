package ptx

import (
	"path/filepath"
	"testing"
	"time"
)

func TestWriteSession(t *testing.T) {
	ns := NewSession{Name: "New", Folder: `C:\Songs\New`, BPM: 143.5, Files: []NewFile{
		{"beat.wav", 48000, 2, 24, 960000, 44, time.Now(), NewFileID()}, {"voice.wav", 48000, 1, 16, 480000, 44, time.Now(), FileID{}}}}
	for i := 0; i < 300; i++ {
		name := []string{"Lead", "Beat"}[i%2]
		tr := NewTrack{Name: name, Stereo: i%2 == 1, DB: -6.5, Pan: -.4, Muted: i == 2}
		tr.Clips = []NewClip{{File: 1 - i%2, Start: 96000, Offset: 24000, Length: 48000}, {File: 1 - i%2, Start: 0, Offset: 0, Length: 48000}}
		ns.Tracks = append(ns.Tracks, tr)
	}
	out := filepath.Join(t.TempDir(), "New.ptx")
	if err := WriteSession(out, ns); err != nil {
		t.Fatal(err)
	}
	if WriteSession(out, ns) == nil {
		t.Fatal("wrote over a session")
	}
	in, err := Inspect(out, "")
	if err != nil {
		t.Fatal(err)
	}
	a := in.Audio
	if len(a.Lines) != 450 || len(a.Mixer.Tracks) != 300 || len(in.Tempo) != 1 || in.Tempo[0].BPM != 143.5 || len(in.Paths) != 1 || in.Paths[0] != "c:/Songs/New/New.ptx" {
		t.Fatal(len(a.Lines), len(a.Mixer.Tracks), in.Tempo, in.Paths)
	}
	l := a.Lines[0]
	if l.Name != "Lead" || len(l.Clips) != 2 || l.Clips[0].File != "voice.wav" || l.Clips[0].Start != 0 || l.Clips[1].Start != 96000 || l.Clips[1].SrcOffset != 24000 || l.Clips[1].Length != 48000 {
		t.Fatalf("%+v", l)
	}
	if r := a.Lines[2]; r.Name != "Beat" || r.Channel != 1 || r.Clips[0].File != "beat.wav" {
		t.Fatalf("%+v", r)
	}
	o := a.Mixer.Tracks[0].Outputs[0]
	if o.DB != -6.5 || o.Pan != -.4 || o.Muted || !a.Mixer.Tracks[2].Outputs[0].Muted {
		t.Fatalf("%+v", o)
	}
	for _, bad := range []NewSession{
		{BPM: 120},
		{BPM: 120, Files: ns.Files, Tracks: []NewTrack{{Clips: []NewClip{{File: 0, Length: 10}}}}},
		{BPM: 120, Files: ns.Files, Tracks: []NewTrack{{Clips: []NewClip{{File: 1, Offset: 1, Length: 480000}}}}},
	} {
		if WriteSession(out+"x", bad) == nil {
			t.Fatalf("%+v", bad)
		}
	}
}
