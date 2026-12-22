package convert

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestFindSessionsAndZip(t *testing.T) {
	d := t.TempDir()
	for _, p := range []string{"A/a.ptx", "A/Session File Backups/old.ptx", "B/sub/b.ptx", "B/sub/._b.ptx", "C/x.txt"} {
		os.MkdirAll(filepath.Join(d, filepath.Dir(p)), 0o755)
		os.WriteFile(filepath.Join(d, p), []byte("x"), 0o644)
	}
	s, err := FindSessions(d)
	if err != nil || len(s) != 2 || filepath.Base(s[0]) != "a.ptx" || filepath.Base(s[1]) != "b.ptx" {
		t.Fatal(s, err)
	}
	zp := filepath.Join(d, "song.zip")
	f, _ := os.Create(zp)
	w := zip.NewWriter(f)
	for _, n := range []string{"Song/Song.ptx", "Song/Audio Files/v.wav", "__MACOSX/Song/._Song.ptx", "../evil.txt"} {
		x, _ := w.Create(n)
		x.Write([]byte("data"))
	}
	w.Close()
	f.Close()
	dir, err := OpenZip(zp)
	if err != nil || dir != filepath.Join(d, "song", "Song") {
		t.Fatal(dir, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Audio Files", "v.wav")); err != nil {
		t.Error("audio not unpacked")
	}
	if _, err := os.Stat(filepath.Join(d, "evil.txt")); err == nil {
		t.Error("a path outside the folder was written")
	}
	if again, err := OpenZip(zp); err != nil || again != dir {
		t.Error("a second open must reuse the folder", again, err)
	}
}

func TestSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x", "s.json")
	if s := LoadSettings(p); !s.Colors || !s.Mixer || s.StartBar != 1 {
		t.Fatal("defaults", s)
	}
	s := Defaults()
	s.Colors, s.VoiceDelayMS = false, 33
	SaveSettings(p, s)
	if g := LoadSettings(p); g.Colors || g.VoiceDelayMS != 33 {
		t.Fatal(g)
	}
}
