// Package convert turns a Pro Tools session into an FL Studio project with the window's settings.
// It does no user interface, so it runs in the background and in batches.
package convert

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

// Settings are the choices of the window and its menu.
type Settings struct {
	Mixer        bool // Tracks + effects; false = Tracks only
	StartBar     int
	AllTracks    bool
	Lines        int // tracks to copy when !AllTracks
	VoiceDelayMS int
	OldTakes     bool
	FixTempo     bool
	Recover      bool
	Fades        bool
	Disk         bool
	FL20         bool
	Colors       bool
	Collect      bool // copy the audio next to the project, in a folder of its own
	OpenFL       bool
	OpenFolder   bool
	// Plugins: "mixed" (the session's own plug-ins when installed, FL's otherwise), "fl" or "same".
	Plugins string
	// NoPlaceholders leaves out the plug-ins FL cannot load instead of naming them in the mixer.
	NoPlaceholders bool
	Theme          string // one of those of the window: "dark", "light"...
}

// Defaults are the settings of a first start.
func Defaults() Settings {
	return Settings{Mixer: true, StartBar: 1, AllTracks: true, Lines: 2, FixTempo: true, Colors: true, OpenFL: true, Plugins: "mixed", Theme: "dark"}
}

// Job is one session to convert.
type Job struct {
	PTX      string
	Folder   string // project folder mode: WAVs the .ptx does not know can be added
	AudioDir string // "" when none was found or chosen
	Out      string // the .flp to write; with Collect, the project goes in a folder of the same name
	Note     string // shown first
	// Edit changes the audio of the session before it is written (the player's edits).
	Edit func(*ptx.PTXAudio)
}

// Result of a conversion.
type Result struct {
	Text string // report
	Flp  string // where the project was written, "" on failure
}

// Suffix is the end of the default project name for the mode.
func (s Settings) Suffix() string {
	if s.Mixer {
		return " - with effects.flp"
	}
	return " - tracks only.flp"
}

// Run converts one session. progress gets values from 0 to 1.
func Run(j Job, s Settings, progress func(float64)) (r Result) {
	if progress == nil {
		progress = func(float64) {}
	}
	defer func() {
		if e := recover(); e != nil {
			r.Text += fmt.Sprintf("\nUnexpected error: %v\n", e)
			r.Flp = ""
		}
	}()
	res, err := ptx.ExtractTempo(j.PTX)
	if err != nil {
		return Result{Text: j.Note + "Could not read the file:\n" + err.Error()}
	}
	text := j.Note + res.Format()
	if len(res.Events) == 0 {
		return Result{Text: text + "\nNo project created."}
	}
	out := j.Out
	collectDir := ""
	if s.Collect {
		collectDir = strings.TrimSuffix(out, filepath.Ext(out))
		if err := os.MkdirAll(collectDir, 0o755); err != nil {
			return Result{Text: text + "\nCould not create the project folder:\n" + err.Error()}
		}
		out = filepath.Join(collectDir, filepath.Base(out))
	}

	startBar := max(s.StartBar, 1)
	events := flp.ShiftToStart(res.Events, startBar)
	distinct := false
	for _, e := range events {
		if e.BPM != events[0].BPM {
			distinct = true
		}
	}
	bpm, clamped := flp.ClampFLTempo(events[0].BPM)
	opts := flp.BuildOptions{Events: res.Events, StartBar: startBar, FL208: s.FL20, NoColors: !s.Colors, Plugins: flp.ParsePluginMode(s.Plugins), NoPlaceholders: s.NoPlaceholders}
	note := ""
	diskOn := s.Disk && j.Folder != ""
	if s.AllTracks || s.Lines > 0 || s.Recover || diskOn {
		au, e := ptx.ReadPTXAudioOpts(j.PTX, ptx.ReadOptions{IncludeFades: s.Fades})
		switch {
		case j.AudioDir == "":
			note += "No audio added: no Audio Files folder found.\n"
		case e != nil && (au == nil || !diskOn):
			note += "No audio added: " + e.Error() + "\n"
		default:
			opts.Audio, opts.AudioDir = au, j.AudioDir
			opts.RecoverTakes = s.Recover
			opts.VoiceDelayMS = float64(s.VoiceDelayMS)
			opts.UsedOnly, opts.ClipsOnly = !s.OldTakes, !s.Mixer
			if !s.AllTracks {
				opts.Lines = s.Lines
				if s.Lines == 0 {
					opts.Lines = -1
				}
			}
			if diskOn {
				note += diskNote(au, j.AudioDir, &opts)
			}
		}
	}
	if opts.Audio != nil && s.FixTempo {
		if g, ok := opts.Audio.LeftoverTempo(res.Events); ok {
			note += "The tempo changes stored in the session are not used: the clips sit on the beats at " +
				ptx.FormatBPM(g) + " BPM all the way, so that tempo is used.\n"
			opts.Events = []ptx.TempoEvent{{Ticks: 0, BPM: g}}
			bpm, clamped = flp.ClampFLTempo(g)
			distinct = false
		} else if len(res.Events) == 1 {
			if g, ok := opts.Audio.GuessTempo(res.Events[0].BPM); ok {
				note += "The clips do not follow the session tempo (" + ptx.FormatBPM(res.Events[0].BPM) +
					" BPM). They sit on the bars at " + ptx.FormatBPM(g) + " BPM, so that tempo is used.\n"
				opts.Events = []ptx.TempoEvent{{Ticks: 0, BPM: g}}
				bpm, clamped = flp.ClampFLTempo(g)
			}
		}
	}
	var copyErr []string
	copied := 0
	if opts.Audio != nil {
		opts.RenderDir = strings.TrimSuffix(out, filepath.Ext(out)) + " - volume"
		if collectDir != "" {
			opts.RenderDir, opts.NameOnly = collectDir, true
			seen := map[string]bool{}
			opts.OnFile = func(p string) {
				if seen[p] {
					return
				}
				seen[p] = true
				if err := copyFile(p, filepath.Join(collectDir, filepath.Base(p))); err != nil {
					copyErr = append(copyErr, filepath.Base(p)+": "+err.Error())
				} else {
					copied++
				}
			}
		}
		opts.Progress = func(done, total int) { progress(0.05 + 0.9*float64(done)/float64(max(total, 1))) }
	}
	if j.Edit != nil && opts.Audio != nil {
		j.Edit(opts.Audio)
		note += "Made from the edit in the player.\n"
	}
	data, report, err := flp.BuildFLPFull(opts)
	if err != nil && opts.Audio != nil { // fall back to a tempo-only project, but say so
		note += "No audio added: " + err.Error() + "\n"
		opts.Audio, report = nil, ""
		data, _, err = flp.BuildFLPFull(opts)
	}
	if err != nil {
		return Result{Text: text + "\nCould not build the project:\n" + err.Error()}
	}
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return Result{Text: text + "\nCould not save the project:\n" + err.Error()}
	}
	progress(1)
	text += "\nFL Studio project saved:\n" + out + "\n"
	if collectDir != "" {
		text += fmt.Sprintf("Complete project folder: %d audio files copied next to the project.\n", copied)
		for i, e := range copyErr {
			if i == 0 {
				text += fmt.Sprintf("%d files could not be copied:\n", len(copyErr))
			}
			text += "  " + e + "\n"
		}
	}
	if startBar > 1 {
		text += fmt.Sprintf("Song start set to bar %d: tempo events and clips were shifted %d bars earlier.\n", startBar, startBar-1)
	}
	text += "Project tempo: " + ptx.FormatBPM(bpm) + " BPM.\n"
	if clamped {
		text += "(Original tempo is outside FL Studio's 10-522 BPM range, so it was limited.)\n"
	}
	if distinct {
		where := "playlist track 1"
		if opts.Audio != nil {
			where = "the playlist line below the audio"
		}
		text += "Tempo automation clip added on " + where + " from bar 1:\n"
		for i, e := range events {
			if i == 0 || e.BPM != events[i-1].BPM {
				text += fmt.Sprintf("  bar %d -> %s BPM\n", int(e.Beats()/4)+1, ptx.FormatBPM(e.BPM))
			}
		}
	}
	if opts.Audio != nil {
		text += "Clips placed in the playlist:\n" + report
		if opts.Audio.OverlapsTrimmed > 0 {
			text += fmt.Sprintf("  %d overlapping clips were trimmed so they do not play twice\n", opts.Audio.OverlapsTrimmed)
		}
	}
	return Result{Text: text + note, Flp: out}
}

func diskNote(au *ptx.PTXAudio, dir string, opts *flp.BuildOptions) string {
	added, skipped, e := ptx.AddDiskTakes(au, dir)
	if e != nil {
		return "WAVs not in the .ptx could not be scanned: " + e.Error() + "\n"
	}
	opts.AddDiskTakes = true
	s := fmt.Sprintf("%d WAV files not in the .ptx were added from their recording time.\n", added)
	if len(skipped) > 0 {
		s += fmt.Sprintf("%d WAV files could not be placed (skipped):\n", len(skipped))
		for i, k := range skipped {
			if i == 20 {
				s += fmt.Sprintf("  ... and %d more\n", len(skipped)-20)
				break
			}
			s += "  " + k.Name + ": " + k.Reason + "\n"
		}
	}
	return s
}

func copyFile(from, to string) error {
	if a, e1 := os.Stat(from); e1 == nil {
		if b, e2 := os.Stat(to); e2 == nil && a.Size() == b.Size() {
			return nil // already there
		}
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".part"
	o, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(o, in); err != nil {
		o.Close()
		os.Remove(tmp)
		return err
	}
	if err := o.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

// AudioDirFor finds the session's audio: the Audio Files folder of a project folder or next
// to the .ptx.
func AudioDirFor(ptxPath, folder string) string {
	if folder != "" {
		d, _ := ptx.FindSessionAudioDir(folder)
		return d
	}
	d := filepath.Join(filepath.Dir(ptxPath), "Audio Files")
	if st, e := os.Stat(d); e == nil && st.IsDir() {
		return d
	}
	return ptx.FindAudioDir(ptxPath)
}

// ErrNoSession is returned when a folder holds no session.
var ErrNoSession = errors.New("no Pro Tools session (.ptx) found")
