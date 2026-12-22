package convert

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

// skipDir: folders that never hold the session to convert.
func skipDir(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, ".") || n == "__macosx" || n == "session file backups" || n == "audio files" ||
		n == "bounced files" || n == "rendered files" || n == "fade files" || n == "video files" || strings.HasSuffix(n, " - volume")
}

// FindSessions lists one session per folder under dir (the most recently saved .ptx of each).
func FindSessions(dir string) ([]string, error) {
	var out []string
	var walk func(d string, depth int)
	walk = func(d string, depth int) {
		ents, err := os.ReadDir(d)
		if err != nil {
			return
		}
		has := false
		for _, e := range ents {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && strings.EqualFold(filepath.Ext(e.Name()), ".ptx") {
				has = true
			}
		}
		if has {
			if p, _, err := ptx.ResolveSessionInput(d); err == nil {
				out = append(out, p)
			}
		}
		if depth >= 6 {
			return
		}
		for _, e := range ents {
			if e.IsDir() && !skipDir(e.Name()) {
				walk(filepath.Join(d, e.Name()), depth+1)
			}
		}
	}
	walk(dir, 0)
	sort.Strings(out)
	if len(out) == 0 {
		return nil, ErrNoSession
	}
	return out, nil
}

// OpenZip unpacks a zipped session next to the .zip, once, and returns the folder that holds the
// .ptx. Copies sent without a zip often arrive damaged; a zip keeps the session intact.
func OpenZip(path string) (string, error) {
	dest := strings.TrimSuffix(path, filepath.Ext(path))
	if d := sessionFolder(dest); d != "" {
		return d, nil // unpacked before
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("could not open the zip: %w", err)
	}
	defer z.Close()
	found := false
	for _, f := range z.File {
		if e := strings.ToLower(filepath.Ext(f.Name)); (e == ".ptx" || e == ptx.ProjectExt) && !strings.Contains(f.Name, "__MACOSX") {
			found = true
		}
	}
	if !found {
		return "", fmt.Errorf("this zip holds no Pro Tools session (.ptx)")
	}
	root, _ := filepath.Abs(dest)
	for _, f := range z.File {
		name := f.Name
		if !utf8.ValidString(name) { // zipped by Windows, in its old alphabet
			name, _ = charmap.CodePage850.NewDecoder().String(name)
		}
		name = strings.ReplaceAll(name, "\\", "/")
		if strings.Contains(name, "__MACOSX/") || strings.HasPrefix(filepath.Base(name), "._") {
			continue
		}
		to := filepath.Join(root, filepath.FromSlash(name))
		if to != root && !strings.HasPrefix(to, root+string(filepath.Separator)) {
			continue // a path that leaves the folder
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(to, 0o755)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return "", err
		}
		if err := unzipOne(f, to); err != nil {
			return "", fmt.Errorf("could not unpack %s: %w", name, err)
		}
	}
	d := sessionFolder(dest)
	if d == "" {
		return "", ErrNoSession
	}
	return d, nil
}

// sessionFolder finds the folder of a session, or of a project of FLPTX, in what was unpacked.
func sessionFolder(dir string) string {
	if s, err := FindSessions(dir); err == nil {
		return filepath.Dir(s[0])
	}
	for _, in := range []string{"", "*", "*/*"} {
		if l, _ := filepath.Glob(filepath.Join(dir, in, "*"+ptx.ProjectExt)); len(l) > 0 {
			return filepath.Dir(l[0])
		}
	}
	return ""
}

func unzipOne(f *zip.File, to string) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	o, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(o, r); err != nil {
		o.Close()
		return err
	}
	return o.Close()
}

// SettingsPath is where the settings are kept between starts.
func SettingsPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "FLPTX", "settings.json")
}

// LoadSettings reads the saved settings; missing ones keep their default.
func LoadSettings(path string) Settings {
	s := Defaults()
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

// SaveSettings keeps the settings for the next start.
func SaveSettings(path string, s Settings) error {
	if path == "" {
		return nil
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(path, b, 0o644)
}
