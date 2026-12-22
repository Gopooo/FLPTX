package convert

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

// Source is a resolved input: a .ptx file, or a project folder and the .ptx chosen in it.
type Source struct {
	PTX     string
	Folder  string // "" for a .ptx file
	Note    string
	Needs   bool   // some of its instruments can only be played by FL Studio
	Lacks   string // what of an FL Studio project could not be brought in
	Project bool   // a project of FLPTX: PTX is its .flptx file
	FLP     string // the FL Studio project the session was made from, "" for a real one
}

// Given is the file the user opened.
func (s Source) Given() string {
	if s.FLP != "" {
		return s.FLP
	}
	return s.PTX
}

// Resolve turns what the user chose (a .ptx or a project folder) into a source.
func Resolve(p string) (Source, error) {
	p = strings.Trim(strings.TrimSpace(p), "\"")
	if p == "" {
		return Source{}, fmt.Errorf("choose a .ptx file or a project folder first")
	}
	path, n, err := ptx.ResolveSessionInput(p)
	if err != nil {
		return Source{}, err
	}
	s := Source{PTX: path}
	if path != p {
		s.Folder = p
		s.Note = "Project folder, using " + filepath.Base(path)
		if n > 1 {
			s.Note += fmt.Sprintf(" (the most recently saved of %d .ptx files)", n)
		}
		s.Note += "\n\n"
	}
	return s, nil
}

// Summary is what the Convert tab shows for a session: tempo and the tracks that will be copied.
func Summary(src Source, s Settings) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = fmt.Sprintf("Unexpected error: %v", r)
		}
	}()
	if src.FLP != "" {
		return src.Note
	}
	if src.Project {
		return ProjectSummary(src.PTX)
	}
	res, err := ptx.ExtractTempo(src.PTX)
	if err != nil {
		return "Could not read the file:\n" + err.Error()
	}
	out = src.Note + res.Format()
	diskOn := s.Disk && src.Folder != ""
	if s.Lines == 0 && !s.AllTracks && !s.Recover && !diskOn && src.Folder == "" {
		return out
	}
	au, err := ptx.ReadPTXAudioOpts(src.PTX, ptx.ReadOptions{IncludeFades: s.Fades})
	if err != nil && (au == nil || src.Folder == "") {
		return out + "\nAudio: " + err.Error() + "\n"
	}
	var sb strings.Builder
	lines := au.Lines
	if !s.OldTakes {
		lines = nil
		for _, l := range au.Lines {
			if !l.Inactive {
				lines = append(lines, l)
			}
		}
	}
	if !s.AllTracks {
		lines = lines[:min(len(lines), s.Lines)]
	}
	fmt.Fprintf(&sb, "\nTracks with clips: %d in the session, %d to copy\n", len(au.Lines), len(lines))
	for i, l := range lines {
		first := float64(l.Clips[0].Start) / float64(au.SampleRate)
		fmt.Fprintf(&sb, "  track %d: %s  (%d clips, first at %s)\n", i+1, l.Name, len(l.Clips), ptx.FormatClock(first))
	}
	if len(au.Unplaced) > 0 {
		fmt.Fprintf(&sb, "Clips placed nowhere: %d (see Info, Unused takes)\n", len(au.Unplaced))
	}
	if dir := AudioDirFor(src.PTX, src.Folder); dir == "" {
		sb.WriteString("No \"Audio Files\" folder found: you will be asked for it.\n")
	} else if sc, e := ptx.ScanAudioDir(dir, au); e == nil {
		fmt.Fprintf(&sb, "Audio found: %d WAV files\n", sc.OnDisk)
		if n := len(sc.NotRegistered); n > 0 {
			fmt.Fprintf(&sb, "WARNING: %d WAV files are not in this .ptx (it may be an older save).\n", n)
		}
	}
	return out + sb.String()
}
