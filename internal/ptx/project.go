package ptx

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ProjectExt is the extension of FLPTX's own projects. A project is a folder: the .flptx file, which is JSON, and
// "Audio Files" next to it. The functions that read a session (ReadPTXAudio, ExtractTempo, Inspect) read them too.
const ProjectExt = ".flptx"

// ProjectVersion is the form of the file that is written. A higher one is refused.
const ProjectVersion = 1

// Project is a session made in FLPTX. Positions and lengths are samples at Rate.
type Project struct {
	Version int            `json:"flptx"`
	App     string         `json:"app"` // the version that saved it
	Name    string         `json:"name"`
	BPM     float64        `json:"bpm"`
	Rate    int            `json:"rate"`
	Tracks  []ProjectTrack `json:"tracks"`
	Files   []ProjectFile  `json:"files"`
}

// ProjectTrack is a track; its name is not that of another.
type ProjectTrack struct {
	Name   string        `json:"name"`
	Stereo bool          `json:"stereo,omitempty"`
	DB     float64       `json:"db"`
	Pan    float64       `json:"pan"` // -1 to 1
	Muted  bool          `json:"muted,omitempty"`
	Clips  []ProjectClip `json:"clips"`
}

// ProjectClip is a part of a file at a place of its track.
type ProjectClip struct {
	Name    string   `json:"name"`
	File    string   `json:"file"`
	Start   int64    `json:"start"`
	Length  int64    `json:"length"`
	Offset  int64    `json:"offset"` // in the file
	FadeIn  int64    `json:"fadeIn,omitempty"`
	FadeOut int64    `json:"fadeOut,omitempty"`
	Gain    float64  `json:"gain,omitempty"`  // dB
	Curve   Envelope `json:"curve,omitempty"` // drawn gain, added to Gain; positions in the file
	Muted   bool     `json:"muted,omitempty"`
	Side    string   `json:"side,omitempty"` // "L" or "R" for one side of a stereo track
}

// ProjectFile is a sound of "Audio Files".
type ProjectFile struct {
	Name string    `json:"name"`
	At   int64     `json:"at"` // where it was recorded: its first sample, may be before the start
	Made time.Time `json:"made"`
	Take bool      `json:"take,omitempty"` // recorded here, not brought in
}

// IsProject tells whether a path is that of a project of FLPTX.
func IsProject(path string) bool { return strings.EqualFold(filepath.Ext(path), ProjectExt) }

// ReadProject reads a project file.
func ReadProject(path string) (*Project, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p := &Project{}
	if err = json.Unmarshal(b, p); err != nil || p.Version < 1 {
		return nil, errors.New("this is not a project of FLPTX, or it is damaged. The copy next to it that ends in .bak is the one before")
	}
	if p.Version > ProjectVersion {
		return nil, fmt.Errorf("this project was saved by a newer FLPTX (%s): get the latest version", p.App)
	}
	if p.Rate != SessionRate || !(p.BPM > 0 && p.BPM < 1000) {
		return nil, errors.New("this project has no tempo or an unknown sample rate")
	}
	names := map[string]bool{}
	for i := range p.Tracks {
		t := &p.Tracks[i]
		t.Name = p.freeName(t.Name, names)
		names[strings.ToLower(t.Name)] = true
		for _, c := range t.Clips {
			if c.File == "" || strings.ContainsAny(c.File, `/\`) || c.Length < 0 || c.Offset < 0 {
				return nil, errors.New("a clip of this project is not in the expected form")
			}
		}
	}
	return p, nil
}

func (p *Project) freeName(n string, taken map[string]bool) string {
	if n = strings.TrimSpace(n); n == "" {
		n = "Track"
	}
	v := n
	for k := 2; taken[strings.ToLower(v)]; k++ {
		v = fmt.Sprintf("%s %d", n, k)
	}
	return v
}

// AddTrack adds a track at the end, under a name that no other has, and returns the name.
func (p *Project) AddTrack(name string, stereo bool) string {
	taken := map[string]bool{}
	for _, t := range p.Tracks {
		taken[strings.ToLower(t.Name)] = true
	}
	name = p.freeName(name, taken)
	p.Tracks = append(p.Tracks, ProjectTrack{Name: name, Stereo: stereo})
	return name
}

// Rename gives a track another name; the name it got.
func (p *Project) Rename(i int, name string) string {
	taken := map[string]bool{}
	for k, t := range p.Tracks {
		if k != i {
			taken[strings.ToLower(t.Name)] = true
		}
	}
	p.Tracks[i].Name = p.freeName(name, taken)
	return p.Tracks[i].Name
}

// Write saves the project. The file is replaced only once the new one is whole; the one before is kept as .bak.
func (p *Project) Write(path string) error {
	p.Version, p.Rate = ProjectVersion, SessionRate
	b, err := json.MarshalIndent(p, "", " ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".flptx-*")
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	os.Chmod(f.Name(), 0o644)
	if old, e := os.ReadFile(path); e == nil && len(old) > 0 {
		os.WriteFile(path+".bak", old, 0o644)
	}
	return os.Rename(f.Name(), path)
}

// audio gives the project in the form a session is read in.
func (p *Project) audio(dir string) *PTXAudio {
	au := &PTXAudio{SampleRate: p.Rate, KeepEmpty: true, Mixer: &Mixer{}}
	used := map[string]bool{}
	for _, t := range p.Tracks {
		lines := []AudioLine{{Name: t.Name}}
		if t.Stereo {
			lines = append(lines, AudioLine{Name: t.Name, Channel: 1})
		}
		for _, c := range t.Clips {
			used[strings.ToLower(c.File)] = true
			a := AudioClip{RegionName: c.Name, File: c.File, Start: c.Start, Length: c.Length, SrcOffset: c.Offset, Muted: c.Muted, FadeIn: c.FadeIn, FadeOut: c.FadeOut}
			for _, g := range c.Curve {
				a.Gain = append(a.Gain, GainPoint{At: g.At, DB: g.DB + c.Gain})
			}
			if len(c.Curve) == 0 && c.Gain != 0 {
				a.Gain = Envelope{{DB: c.Gain}}
			}
			for q := range lines {
				if len(lines) == 1 || c.Side == "" || (c.Side == "R") == (q == 1) {
					lines[q].Clips = append(lines[q].Clips, a)
				}
			}
		}
		au.Lines = append(au.Lines, lines...)
		au.Mixer.Tracks = append(au.Mixer.Tracks, MixTrack{Name: t.Name, Outputs: []Output{{Bus: "Out 1-2", Target: -1, DB: t.DB, Pan: math.Max(-1, math.Min(1, t.Pan)), Muted: t.Muted}}})
	}
	for _, f := range p.Files {
		au.RegisteredFiles = append(au.RegisteredFiles, f.Name)
		if used[strings.ToLower(f.Name)] || dir == "" {
			continue
		}
		w, err := ReadWavInfo(filepath.Join(dir, f.Name))
		if err != nil || w.Frames <= 0 {
			continue
		}
		c := AudioClip{RegionName: strings.TrimSuffix(f.Name, filepath.Ext(f.Name)), File: f.Name, Start: f.At, Length: w.Frames}
		if c.Start < 0 {
			c.SrcOffset, c.Length, c.Start = -c.Start, c.Length+c.Start, 0
		}
		if c.Length > 0 {
			au.Unplaced = append(au.Unplaced, c)
		}
	}
	return au
}

func readProjectAudio(path string) (*PTXAudio, error) {
	p, err := ReadProject(path)
	if err != nil {
		return nil, err
	}
	return p.audio(filepath.Join(filepath.Dir(path), "Audio Files")), nil
}

func inspectProject(path, audioDir string) (*Info, error) {
	p, err := ReadProject(path)
	if err != nil {
		return nil, err
	}
	in := &Info{Path: path, AudioDir: audioDir, App: "FLPTX", Version: p.App, Rate: p.Rate, Bits: 24, PluginNames: map[string]string{}, Tempo: []TempoEvent{{BPM: p.BPM}}, Audio: p.audio(audioDir)}
	if st, err := os.Stat(path); err == nil {
		in.Dates = append(in.Dates, st.ModTime())
	}
	places := map[string]int64{}
	for _, f := range p.Files {
		x := FileInfo{Name: f.Name, Rate: p.Rate, Bits: 24, Created: f.Made}
		if w, err := ReadWavInfo(filepath.Join(audioDir, f.Name)); err == nil && w.SampleRate > 0 {
			x.Seconds = float64(w.Frames) / float64(w.SampleRate)
		}
		places[f.Name] = f.At
		in.Files = append(in.Files, x)
	}
	in.place()
	for i := range in.Files {
		if f := &in.Files[i]; f.Usage == Unused {
			f.Places = []Placement{{"", math.Max(0, float64(places[f.Name])/float64(p.Rate)), f.Seconds, false}}
		}
	}
	if audioDir != "" {
		for i := range in.Files {
			in.Files[i].Missing = FindAudioFile(audioDir, in.Files[i].Name) == ""
		}
	}
	return in, nil
}
