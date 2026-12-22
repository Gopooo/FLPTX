package ptx

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

func TestFindGarbled(t *testing.T) {
	const real = "Hi Hat 🤢 [ OUT™ ] é_01.L.wav"
	for name, disk := range map[string]string{
		"dos":     must(charmap.CodePage850.NewDecoder().String(real)),
		"dos us":  must(charmap.CodePage437.NewDecoder().String(real)),
		"windows": must(charmap.Windows1252.NewDecoder().String("Voix é_01.wav")),
		"mac":     must(charmap.Macintosh.NewDecoder().String(real)),
		"accents": norm.NFD.String(real),
		"blanks":  "Hi Hat ____ [ OUT_ ] _ _01.L.wav",
		"same":    real,
	} {
		want := real
		if name == "windows" {
			want = "Voix é_01.wav"
		}
		if name == "blanks" {
			disk = "Hi Hat ____ [ OUT_ ] __01.L.wav"
		}
		dir := t.TempDir()
		for _, n := range []string{disk, "Hi Hat_01.L.wav", "Hi Hat 🤢 [ OUT™ ] é_01.R.wav", "Voix è_01.wav"} {
			if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := filepath.Base(FindAudioFile(dir, want)); got != disk {
			t.Errorf("%s: %q, not %q", name, got, disk)
		}
		sc, err := ScanAudioDir(dir, &PTXAudio{RegisteredFiles: []string{want, "Hi Hat_01.L.wav", "Hi Hat 🤢 [ OUT™ ] é_01.R.wav", "Voix è_01.wav"}})
		if err != nil || len(sc.NotRegistered) > 0 {
			t.Errorf("%s: unknown %q %v", name, sc.NotRegistered, err)
		}
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Voix è.wav"), nil, 0o644)
	if p := FindAudioFile(dir, "Voix é.wav"); p != "" {
		t.Error("another file:", p)
	}
	os.WriteFile(filepath.Join(dir, "Voix _.wav"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "Voix ?.wav"), nil, 0o644)
	if p := FindAudioFile(dir, "Voix é.wav"); p != "" {
		t.Error("a guess between two:", p)
	}
}

func must(s string, err error) string {
	if err != nil {
		panic(err)
	}
	return s
}
