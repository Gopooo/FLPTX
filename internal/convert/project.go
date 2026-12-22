package convert

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/sound"
	"github.com/alengaa/ptx-to-flp/internal/stretch"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

var bpmIn = regexp.MustCompile(`(?i)(?:^|[^0-9.])([0-9]{2,3}(?:\.[0-9]+)?)[\s_-]*bpm|bpm[\s_-]*([0-9]{2,3}(?:\.[0-9]+)?)`)

// GuessBPM finds a tempo in the name of a file, as beats often have; 0 when there is none.
func GuessBPM(name string) float64 {
	m := bpmIn.FindStringSubmatch(name)
	if m == nil {
		return 0
	}
	v, _ := strconv.ParseFloat(m[1]+m[2], 64)
	if v < 40 || v > 300 {
		return 0
	}
	return v
}

// NewProject makes a project folder in parent, ready to record on: the beat, when one is given, and tracks for the
// voice. It returns the path of the project file.
func NewProject(parent, name string, bpm float64, beat, app string) (string, error) {
	if name = safeName(strings.TrimSpace(name)); name == "" {
		return "", errors.New("the session needs a name")
	}
	if bpm < 20 || bpm > 400 {
		return "", errors.New("the tempo must be between 20 and 400 BPM")
	}
	dir := filepath.Join(parent, name)
	for n := 2; ; n++ {
		if _, err := os.Stat(dir); err != nil {
			break
		}
		dir = filepath.Join(parent, fmt.Sprintf("%s %d", name, n))
	}
	if err := os.MkdirAll(filepath.Join(dir, "Audio Files"), 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, filepath.Base(dir)+ptx.ProjectExt)
	p := &ptx.Project{App: app, Name: name, BPM: bpm}
	if beat == "" {
		p.AddTrack("Beat", true)
	} else {
		if err := ImportSound(p, path, beat, "", 0); err != nil {
			os.RemoveAll(dir) // made just above
			return "", err
		}
		p.BPM = bpm
	}
	for _, t := range []string{"Lead", "Doubles", "Ad-libs", "Track 5", "Track 6", "Track 7", "Track 8"} {
		p.AddTrack(t, false)
	}
	return path, p.Write(path)
}

// freeFile is a name no file of a folder has: stem.wav, or stem 2.wav...
func freeFile(dir, stem string) string {
	stem = safeName(stem)
	n := stem + ".wav"
	for k := 2; ; k++ {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			return n
		}
		n = fmt.Sprintf("%s %d.wav", stem, k)
	}
}

// ImportSound copies a sound in a project (its file is at path), as a 24-bit WAV at 48 kHz.
// It goes at a place of the track named, when there is room, or on a new track. Without a name it goes on the Beat
// track while that is empty. The first sound on the Beat track is at the start, and gives the tempo of its name.
func ImportSound(p *ptx.Project, path, from, track string, at int64) error {
	m, _, err := sound.Read(from)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(from), err)
	}
	s := &wav.Sound{Rate: m.Rate, Channels: m.Channels, Data: m.Data[m.First*m.Channels : m.Last*m.Channels]}
	if s.Channels > 2 {
		s = firstTwo(s)
	}
	if s.Rate != ptx.SessionRate {
		s = &wav.Sound{Rate: ptx.SessionRate, Channels: s.Channels, Data: stretch.Rate(s.Data, s.Channels, s.Rate, ptx.SessionRate)}
	}
	if k := peak(s.Data); k > 1 {
		s.Data = append([]float32(nil), s.Data...)
		lower(s.Data, 1/k)
	}
	stem := strings.TrimSuffix(filepath.Base(from), filepath.Ext(from))
	n := int64(s.Frames())
	at = max(0, at)
	first, to, beat := true, -1, -1
	for i, t := range p.Tracks {
		first = first && len(t.Clips) == 0
		if len(t.Clips) == 0 && strings.EqualFold(t.Name, "Beat") {
			beat = i
		}
		if track != "" && strings.EqualFold(t.Name, track) && fits(t, s.Channels, at, n) {
			to = i
		}
	}
	if track == "" {
		to = beat
	}
	if to < 0 {
		name := stem
		if first && track == "" {
			name = "Beat"
		}
		p.AddTrack(name, s.Channels == 2)
		if to = len(p.Tracks) - 1; first && track == "" {
			p.Tracks = append([]ptx.ProjectTrack{p.Tracks[to]}, p.Tracks[:to]...)
			to, beat = 0, 0
		}
	}
	if first && to == beat {
		at = 0
		if b := GuessBPM(stem); b > 0 {
			p.BPM = b
		}
	}
	t := &p.Tracks[to]
	if len(t.Clips) == 0 {
		t.Stereo = s.Channels == 2
	} else if t.Stereo && s.Channels == 1 {
		two := make([]float32, 0, 2*len(s.Data))
		for _, v := range s.Data {
			two = append(two, v, v)
		}
		s = &wav.Sound{Rate: s.Rate, Channels: 2, Data: two}
	}
	dir := filepath.Join(filepath.Dir(path), "Audio Files")
	name := freeFile(dir, stem)
	if err = wav.Write24(filepath.Join(dir, name), s.Rate, s.Channels, s.Data); err != nil {
		return err
	}
	if _, err = ptx.NumberWAV(filepath.Join(dir, name), map[ptx.FileID]bool{}); err != nil {
		return err
	}
	t.Clips = append(t.Clips, ptx.ProjectClip{Name: stem, File: name, Start: at, Length: n})
	p.Files = append(p.Files, ptx.ProjectFile{Name: name, At: at, Made: time.Now().UTC().Truncate(time.Second)})
	return nil
}

// fits tells whether a sound can go on a track without covering anything there.
func fits(t ptx.ProjectTrack, channels int, at, n int64) bool {
	for _, c := range t.Clips {
		if (channels == 2 && !t.Stereo) || (c.Start < at+n && at < c.Start+c.Length) {
			return false
		}
	}
	return true
}

// NextTake is the name of the next recording of a track: Lead_01.wav, Lead_02.wav...
func NextTake(p *ptx.Project, path, track string) string {
	dir := filepath.Join(filepath.Dir(path), "Audio Files")
	taken := map[string]bool{}
	for _, f := range p.Files {
		taken[strings.ToLower(f.Name)] = true
	}
	for k := 1; ; k++ {
		n := fmt.Sprintf("%s_%02d.wav", safeName(track), k)
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil && !taken[strings.ToLower(n)] {
			return n
		}
	}
}

// PackProject puts a project and the sounds it lists in one zip. With used, only the sounds that are on a track.
func PackProject(path, out string, used bool, progress func(float64)) (files int, err error) {
	p, err := ptx.ReadProject(path)
	if err != nil {
		return 0, err
	}
	on := map[string]bool{}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			on[strings.ToLower(c.File)] = true
		}
	}
	q := *p
	q.Files = nil
	for _, f := range p.Files {
		if !used || on[strings.ToLower(f.Name)] {
			q.Files = append(q.Files, f)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), ".flptx-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	z := zip.NewWriter(tmp)
	top := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	side := filepath.Join(filepath.Dir(tmp.Name()), filepath.Base(tmp.Name())+ptx.ProjectExt)
	if err = q.Write(side); err != nil {
		return 0, err
	}
	defer os.Remove(side)
	add := func(from, as string, m uint16) error {
		f, err := os.Open(from)
		if err != nil {
			return err
		}
		defer f.Close()
		w, err := z.CreateHeader(&zip.FileHeader{Name: top + "/" + as, Method: m, Modified: time.Now()})
		if err == nil {
			_, err = io.Copy(w, f)
		}
		return err
	}
	if err = add(side, top+ptx.ProjectExt, zip.Deflate); err != nil {
		return 0, err
	}
	for i, f := range q.Files {
		progress(float64(i) / float64(len(q.Files)))
		err = add(filepath.Join(filepath.Dir(path), "Audio Files", f.Name), "Audio Files/"+f.Name, zip.Deflate)
		if errors.Is(err, os.ErrNotExist) {
			return 0, fmt.Errorf("%s is missing from the project: nothing was packed", f.Name)
		}
		if err != nil {
			return 0, err
		}
		files++
	}
	if err = z.Close(); err == nil {
		err = tmp.Close()
	}
	if err != nil {
		return 0, err
	}
	os.Chmod(tmp.Name(), 0o644)
	return files, os.Rename(tmp.Name(), out)
}

// ProjectSummary is what the convert window shows of a project.
func ProjectSummary(path string) string {
	p, err := ptx.ReadProject(path)
	if err != nil {
		return err.Error()
	}
	var b strings.Builder
	end, takes := int64(0), 0
	for _, f := range p.Files {
		if f.Take {
			takes++
		}
	}
	for i, t := range p.Tracks {
		for _, c := range t.Clips {
			end = max(end, c.Start+c.Length)
		}
		kind := "mono"
		if t.Stereo {
			kind = "stereo"
		}
		fmt.Fprintf(&b, "  track %d: %s (%s, clips: %d)\n", i+1, t.Name, kind, len(t.Clips))
	}
	s := int(math.Round(float64(end) / ptx.SessionRate))
	return fmt.Sprintf("FLPTX PROJECT: %s\n%s BPM, %d Hz, %d:%02d, %d recordings\n\n%s", path, ptx.FormatBPM(p.BPM), p.Rate, s/60, s%60, takes, b.String())
}
