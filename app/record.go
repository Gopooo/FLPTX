package main

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/alengaa/ptx-to-flp/internal/convert"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/stems"
	"github.com/alengaa/ptx-to-flp/internal/wav"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// recording is a take being written.
type recording struct {
	w    *wav.Writer
	name string // of the file
	path string
	err  error
}

// Beat is a sound chosen for a new session.
type Beat struct {
	Path, Name string
	BPM        float64 // found in its name, 0 when it is not there
}

var soundFilter = []runtime.FileFilter{{DisplayName: "Sounds (*.wav, *.mp3, *.m4a...)", Pattern: "*.wav;*.mp3;*.m4a;*.aac;*.flac;*.ogg;*.aif;*.aiff"}}

// BeatInfo describes a sound dropped on the window.
func (a *App) BeatInfo(p string) Beat { return BeatOf(p) }

// BeatOf describes a sound.
func BeatOf(p string) Beat {
	n := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	return Beat{Path: p, Name: n, BPM: convert.GuessBPM(n)}
}

// NewProject asks where to save a session to record on, makes it and opens it. The name typed there is that of the
// session, which gets a folder of its own.
func (a *App) NewProject(name string, bpm float64, beat string) Loaded {
	at := ""
	for _, r := range a.Recents() { // next to the last one
		if ptx.IsProject(r.Path) {
			at = filepath.Dir(filepath.Dir(r.Path))
			break
		}
	}
	if at == "" && beat != "" {
		at = filepath.Dir(beat)
	}
	out, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Where should the session go? It gets a folder of its own", DefaultDirectory: at,
		DefaultFilename: name + ptx.ProjectExt, CanCreateDirectories: true, Filters: []runtime.FileFilter{{DisplayName: "FLPTX session (*.flptx)", Pattern: "*.flptx"}}})
	if err != nil || out == "" {
		return Loaded{}
	}
	name = filepath.Base(out)
	if ptx.IsProject(name) {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	p, err := convert.NewProject(filepath.Dir(out), name, bpm, beat, version)
	if err != nil {
		return Loaded{Error: "The session could not be made:\n" + err.Error()}
	}
	return a.loadProject(p)
}

func (a *App) loadProject(p string) Loaded {
	if _, err := ptx.ReadProject(p); err != nil {
		return Loaded{Path: p, Error: "Could not open the project:\n" + err.Error()}
	}
	a.saveProject() // the one that was open
	os.MkdirAll(filepath.Join(filepath.Dir(p), "Audio Files"), 0o755)
	a.mu.Lock()
	a.rev++
	a.player, a.playerFor = nil, ""
	key := fmt.Sprint("project ", a.rev)
	a.mu.Unlock()
	a.src, a.info, a.find = convert.Source{PTX: p, Project: true}, nil, ""
	addRecent(p)
	return Loaded{Path: p, Name: filepath.Base(p), Summary: convert.ProjectSummary(p), Project: true, Key: key}
}

// change reads the open project, with the tracks as they are in the player, lets f change it, and saves it.
func (a *App) change(f func(*ptx.Project) error) error {
	a.projMu.Lock()
	defer a.projMu.Unlock()
	if !a.src.Project {
		return fmt.Errorf("no project is open")
	}
	p, err := ptx.ReadProject(a.src.PTX)
	if err != nil {
		return err
	}
	if pl := a.openPlayer(); pl != nil {
		pl.SaveTo(p)
	}
	if f != nil {
		if err = f(p); err != nil {
			return err
		}
	}
	p.App = version
	return p.Write(a.src.PTX)
}

// openPlayer is the player when it plays the open session.
func (a *App) openPlayer() *stems.Player {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.player == nil || !strings.HasPrefix(a.playerFor, a.src.PTX+"|") {
		return nil
	}
	return a.player
}

func (a *App) saveProject() error {
	if !a.src.Project || a.openPlayer() == nil {
		return nil
	}
	return a.change(nil)
}

// ProjectSave saves the open project. It returns what went wrong, or "".
func (a *App) ProjectSave() string {
	if err := a.saveProject(); err != nil {
		return "The project was not saved: " + err.Error()
	}
	a.infoMu.Lock()
	a.info = nil
	a.infoMu.Unlock()
	return ""
}

func said(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// remake changes the project for the page to open it again. The player has the tracks as they were: it is let go, or
// it would put them back when it is closed.
func (a *App) remake(f func(*ptx.Project) error) error {
	err := a.change(f)
	if err == nil {
		a.mu.Lock()
		a.player, a.playerFor = nil, ""
		a.mu.Unlock()
	}
	return err
}

// ProjectTrack adds ("add"), renames ("rename") or deletes ("delete") the i-th track, or deletes the empty
// ones ("clean"). Without a name a new one is called Track 5, Track 6... The page then opens the
// project again.
func (a *App) ProjectTrack(op string, i int, name string, stereo bool) string {
	return said(a.remake(func(p *ptx.Project) error {
		if op != "add" && op != "clean" && (i < 0 || i >= len(p.Tracks)) {
			return fmt.Errorf("there is no such track")
		}
		switch op {
		case "add":
			for k := len(p.Tracks) + 1; name == ""; k++ {
				name = fmt.Sprint("Track ", k)
				for _, t := range p.Tracks {
					if strings.EqualFold(t.Name, name) {
						name = ""
						break
					}
				}
			}
			p.AddTrack(name, stereo)
		case "clean": // the tracks with nothing on them
			var keep []ptx.ProjectTrack
			for _, t := range p.Tracks {
				if len(t.Clips) > 0 {
					keep = append(keep, t)
				}
			}
			if len(keep) == 0 {
				return fmt.Errorf("every track is empty: a project needs one")
			}
			p.Tracks = keep
		case "rename":
			p.Rename(i, name)
		case "delete":
			if len(p.Tracks) == 1 {
				return fmt.Errorf("a project needs a track")
			}
			p.Tracks = append(p.Tracks[:i], p.Tracks[i+1:]...)
		}
		return nil
	}))
}

// ProjectBPM changes the tempo. Clips stay where they are, in time.
func (a *App) ProjectBPM(bpm float64) string {
	if bpm < 20 || bpm > 400 {
		return "the tempo must be between 20 and 400 BPM"
	}
	return said(a.remake(func(p *ptx.Project) error { p.BPM = bpm; return nil }))
}

// ProjectImport brings a sound in at a place in samples, on a track when there is room, or on one of its own. from is "" to ask for it.
func (a *App) ProjectImport(from string, at int, track string) string {
	if from == "" {
		p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose a sound to add", Filters: soundFilter})
		if err != nil || p == "" {
			return "-"
		}
		from = p
	}
	return said(a.remake(func(p *ptx.Project) error { return convert.ImportSound(p, a.src.PTX, from, track, int64(at)) }))
}

// ProjectPack saves the project and its sounds in one zip.
func (a *App) ProjectPack() string {
	if err := a.saveProject(); err != nil {
		return "The project was not saved: " + err.Error()
	}
	src := a.src
	name := strings.TrimSuffix(filepath.Base(src.PTX), filepath.Ext(src.PTX))
	out, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Pack the project in one file", DefaultDirectory: filepath.Dir(filepath.Dir(src.PTX)),
		DefaultFilename: name + ".zip", Filters: []runtime.FileFilter{{DisplayName: "Zip (*.zip)", Pattern: "*.zip"}}})
	if err != nil || out == "" {
		return ""
	}
	if !strings.EqualFold(filepath.Ext(out), ".zip") {
		out += ".zip"
	}
	a.start("Packing the project", func(step func(float64)) (string, string) {
		n, err := convert.PackProject(src.PTX, out, false, step)
		if err != nil {
			return "Nothing packed:\n" + err.Error(), ""
		}
		if a.cfg.OpenFolder {
			reveal(out)
		}
		return fmt.Sprintf("PACKED: %s\nThe project and its %d sounds, unused takes included. FLPTX opens the zip directly.", out, n), ""
	})
	return "Packing..."
}

// RecStart begins a take of a track. at is where it starts on the timeline, in samples, and to where it ends, or 0:
// the track is not heard there meanwhile.
func (a *App) RecStart(track string, at, to, channels int) string {
	a.recMu.Lock()
	defer a.recMu.Unlock()
	if a.rec != nil {
		return "a take is already being recorded"
	}
	var r recording
	err := a.change(func(p *ptx.Project) error {
		r.name = convert.NextTake(p, a.src.PTX, track)
		r.path = filepath.Join(filepath.Dir(a.src.PTX), "Audio Files", r.name)
		w, err := wav.Create(r.path, ptx.SessionRate, max(1, min(2, channels)))
		if err != nil {
			return err
		}
		r.w = w
		// it is listed at once: whatever happens, it is found with the unused takes
		p.Files = append(p.Files, ptx.ProjectFile{Name: r.name, At: int64(at), Made: time.Now().UTC().Truncate(time.Second), Take: true})
		return nil
	})
	if err != nil {
		if r.w != nil {
			r.w.Close()
		}
		return err.Error()
	}
	a.rec = &r
	if to <= at {
		to = math.MaxInt64
	}
	if pl := a.openPlayer(); pl != nil {
		pl.Hole(track, int64(at), int64(to))
	}
	return ""
}

// RecData adds sound to the take: 32-bit floats, base64.
func (a *App) RecData(data string) string {
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return err.Error()
	}
	d := make([]float32, len(b)/4)
	for i := range d {
		d[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	a.recMu.Lock()
	defer a.recMu.Unlock()
	if a.rec == nil {
		return "nothing is being recorded"
	}
	if err = a.rec.w.Write(d); err != nil && a.rec.err == nil {
		a.rec.err = err
	}
	return said(a.rec.err)
}

// Take is a finished recording, as the player knows it.
type Take struct {
	Src    int
	Source stems.PlayerSource
	Name   string
	Peak   float64
	Error  string
}

// RecStop ends the take. at is where its first sample is on the timeline. With drop it is thrown away.
func (a *App) RecStop(at int, drop bool) Take {
	a.recMu.Lock()
	defer a.recMu.Unlock()
	r := a.rec
	if r == nil {
		return Take{Error: "nothing is being recorded"}
	}
	a.rec = nil
	if pl := a.openPlayer(); pl != nil {
		pl.Hole("", 0, 0)
	}
	err := r.w.Close()
	empty := r.w.Frames() == 0
	if drop || empty {
		os.Remove(r.path) // a file this take made
		a.change(func(p *ptx.Project) error {
			for i, f := range p.Files {
				if f.Name == r.name {
					p.Files = append(p.Files[:i], p.Files[i+1:]...)
					break
				}
			}
			return nil
		})
		if drop {
			return Take{}
		}
		return Take{Error: "the microphone sent nothing"}
	}
	if err == nil {
		err = r.err
	}
	t := Take{Name: strings.TrimSuffix(r.name, ".wav"), Peak: r.w.Peak()}
	if err != nil {
		t.Error = "a part of the take could not be written: " + err.Error()
	}
	if _, err := ptx.NumberWAV(r.path, map[ptx.FileID]bool{}); err != nil && t.Error == "" {
		t.Error = err.Error()
	}
	a.change(func(p *ptx.Project) error {
		for i := range p.Files {
			if p.Files[i].Name == r.name {
				p.Files[i].At = int64(at)
			}
		}
		return nil
	})
	pl := a.openPlayer()
	if pl == nil {
		t.Error = "the project was closed: the take is with its unused takes"
		return t
	}
	t.Src, t.Source, err = pl.AddFile(r.path, r.name)
	if err != nil {
		t.Error = err.Error()
	}
	return t
}
