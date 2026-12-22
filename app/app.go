package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/alengaa/ptx-to-flp/internal/convert"
	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/report"
	"github.com/alengaa/ptx-to-flp/internal/stems"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App holds what the window works on. Its exported methods are called from the page.
type App struct {
	ctx  context.Context
	mu   sync.Mutex
	cfg  convert.Settings
	busy bool

	infoMu sync.Mutex
	src    convert.Source
	find   string // where the sounds of an FL Studio project were looked for
	info   *ptx.Info

	player    *stems.Player
	playerFor string // the session the player was opened for
	editsFile string // where its edits are kept

	projMu sync.Mutex // the project file
	rev    int
	recMu  sync.Mutex
	rec    *recording
}

func newApp() *App { return &App{cfg: convert.LoadSettings(convert.SettingsPath())} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	runtime.OnFileDrop(ctx, func(x, y int, paths []string) {
		if len(paths) > 0 {
			runtime.EventsEmit(ctx, "dropped", paths[0], x, y)
		}
	})
}

// domReady opens a session given on the command line ("Open with FLPTX").
func (a *App) domReady(ctx context.Context) {
	runtime.EventsOnce(ctx, "ready", func(...interface{}) {
		if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
			runtime.EventsEmit(ctx, "dropped", os.Args[1])
		}
	})
}

func (a *App) beforeClose(ctx context.Context) bool {
	a.recMu.Lock()
	if a.rec != nil { // the take stays with the unused ones
		a.rec.w.Close()
		a.rec = nil
	}
	a.recMu.Unlock()
	a.saveProject()
	convert.SaveSettings(convert.SettingsPath(), a.cfg)
	return false
}

// Version of the program.
func (a *App) Version() string { return version }

// Settings returns the saved settings.
func (a *App) Settings() convert.Settings { return a.cfg }

// SetSettings keeps new settings.
func (a *App) SetSettings(s convert.Settings) {
	a.cfg = s
	convert.SaveSettings(convert.SettingsPath(), s)
}

// Loaded is what the page shows after a session was chosen.
type Loaded struct {
	Path    string // what to show in the field
	Name    string
	Summary string
	Error   string
	Project bool   // a project of FLPTX
	FL      bool   // an FL Studio project
	Warn    string // what of it is not there
	Key     string // changes when what was prepared changes
	HasFL   bool   // FL Studio is on this computer
	Render  bool   // FL Studio can be asked for the rest
}

// PickSession asks for a .ptx or a zipped session.
func (a *App) PickSession() Loaded {
	p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose a Pro Tools session or an FL Studio project",
		Filters: []runtime.FileFilter{{DisplayName: "Sessions and projects (*.ptx, *.flp, *.flptx, *.zip)", Pattern: "*.ptx;*.flp;*.flptx;*.zip"}}})
	if err != nil || p == "" {
		return Loaded{}
	}
	return a.Load(p)
}

// PickProjectFolder asks for a project folder.
func (a *App) PickProjectFolder() Loaded {
	p, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose the Pro Tools project folder (the one with the .ptx)"})
	if err != nil || p == "" {
		return Loaded{}
	}
	return a.Load(p)
}

// Load reads a session (.ptx, project folder or .zip).
func (a *App) Load(p string) Loaded {
	a.saveProject() // the one that is open
	given := p
	if strings.EqualFold(filepath.Ext(p), ".flp") {
		return a.loadFLP(p)
	}
	if st, err := os.Stat(p); err == nil && st.IsDir() { // the folder of a project
		if l, _ := filepath.Glob(filepath.Join(p, "*"+ptx.ProjectExt)); len(l) == 1 {
			p = l[0]
		}
	}
	if ptx.IsProject(p) {
		return a.loadProject(p)
	}
	if strings.EqualFold(filepath.Ext(p), ".zip") {
		dir, err := convert.OpenZip(p)
		if err != nil {
			return Loaded{Path: p, Error: "Could not use the zip:\n" + err.Error()}
		}
		p = dir
		if l, _ := filepath.Glob(filepath.Join(p, "*"+ptx.ProjectExt)); len(l) == 1 {
			return a.loadProject(l[0])
		}
	}
	src, err := convert.Resolve(p)
	if err != nil {
		return Loaded{Path: p, Error: "Could not read the session:\n" + err.Error()}
	}
	a.src, a.info = src, nil
	addRecent(given)
	return Loaded{Path: p, Name: filepath.Base(src.PTX), Summary: convert.Summary(src, a.cfg)}
}

// Summary shows the session again with the current settings.
func (a *App) Summary() string {
	if a.src.PTX == "" {
		return ""
	}
	return convert.Summary(a.src, a.cfg)
}

func (a *App) start(label string, work func(step func(float64)) (string, string)) bool {
	a.mu.Lock()
	if a.busy {
		a.mu.Unlock()
		return false
	}
	a.busy = true
	a.mu.Unlock()
	runtime.EventsEmit(a.ctx, "progress", label, 0.0)
	go func() {
		text, flp := "", ""
		defer func() {
			if r := recover(); r != nil {
				text = fmt.Sprintf("Unexpected error: %v", r)
			}
			a.mu.Lock()
			a.busy = false
			a.mu.Unlock()
			runtime.EventsEmit(a.ctx, "done", text, flp)
		}()
		last := -1
		text, flp = work(func(f float64) {
			if p := int(f * 1000); p != last {
				last = p
				runtime.EventsEmit(a.ctx, "progress", label, f)
			}
		})
	}()
	return true
}

// Convert asks where to save, then builds the project in the background ("progress" and
// "done" events follow). withTakes adds every old and unused take, muted.
func (a *App) Convert(withTakes bool) string { return a.convert(withTakes, nil) }

// PlayerToFL creates the FL Studio project from the player's edit.
func (a *App) PlayerToFL() string {
	a.mu.Lock()
	p := a.player
	a.mu.Unlock()
	if p == nil || !strings.HasPrefix(a.playerFor, a.src.PTX+"|") {
		return "Open a session in the player first."
	}
	return a.convert(false, p.ApplyTo)
}

func (a *App) convert(withTakes bool, edit func(*ptx.PTXAudio)) string {
	if a.src.FLP != "" {
		return "This is already an FL Studio project."
	}
	if a.src.PTX == "" {
		return "Choose a .ptx file or a project folder first."
	}
	s := a.cfg
	stem := strings.TrimSuffix(filepath.Base(a.src.PTX), filepath.Ext(a.src.PTX))
	name := stem + s.Suffix()
	if withTakes {
		s.OldTakes, s.Recover, s.AllTracks, s.Mixer = true, true, true, false
		name = stem + " - with unused takes.flp"
	}
	if edit != nil {
		s.AllTracks = true
		name = stem + " - edited.flp"
	}
	out, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Save the FL Studio project", DefaultDirectory: filepath.Dir(a.src.Given()),
		DefaultFilename: name, Filters: []runtime.FileFilter{{DisplayName: "FL Studio project (*.flp)", Pattern: "*.flp"}}})
	if err != nil || out == "" {
		return ""
	}
	if !strings.EqualFold(filepath.Ext(out), ".flp") {
		out += ".flp"
	}
	dir := convert.AudioDirFor(a.src.PTX, a.src.Folder)
	if dir == "" {
		dir, _ = runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "No Audio Files folder found. Choose the folder with the WAV files"})
	}
	job := convert.Job{PTX: a.src.PTX, Folder: a.src.Folder, AudioDir: dir, Out: out, Note: a.src.Note, Edit: edit}
	a.start("Creating", func(step func(float64)) (string, string) {
		r := convert.Run(job, s, step)
		if r.Flp != "" {
			if s.OpenFL {
				openPath(r.Flp)
			}
			if s.OpenFolder {
				reveal(r.Flp)
			}
		}
		return r.Text, r.Flp
	})
	return "Creating the project..."
}

// ExportStems writes one WAV per track of the session, in a folder of its own.
func (a *App) ExportStems(edited bool) string {
	if a.src.PTX == "" {
		return "Choose a .ptx file or a project folder first."
	}
	out, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Where should the stems folder go?",
		DefaultDirectory: filepath.Dir(a.src.Given()), CanCreateDirectories: true})
	if err != nil || out == "" {
		return ""
	}
	dir := convert.AudioDirFor(a.src.PTX, a.src.Folder)
	if dir == "" {
		dir, _ = runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "No Audio Files folder found. Choose the folder with the WAV files"})
	}
	src := a.src
	var edit func(*ptx.PTXAudio)
	if p := a.thePlayer(); edited && p != nil {
		edit = p.ApplyTo
	}
	a.start("Exporting stems", func(step func(float64)) (string, string) {
		r, err := stems.Export(src.PTX, dir, out, edit, step)
		if err != nil {
			return src.Note + "No stems exported:\n" + err.Error(), ""
		}
		openPath(r.Dir)
		return src.Note + r.Text, ""
	})
	return "Exporting stems..."
}

// Bounce mixes the session into one stereo WAV, next to the session unless the user picks
// another folder.
func (a *App) Bounce(mp3 bool) string {
	if a.src.PTX == "" {
		return "Choose a .ptx file or a project folder first."
	}
	out, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Where should the bounce go?",
		DefaultDirectory: filepath.Dir(a.src.Given()), CanCreateDirectories: true})
	if err != nil || out == "" {
		return ""
	}
	dir := convert.AudioDirFor(a.src.PTX, a.src.Folder)
	if dir == "" {
		dir, _ = runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "No Audio Files folder found. Choose the folder with the WAV files"})
	}
	src := a.src
	a.start("Bouncing", func(step func(float64)) (string, string) {
		r, err := stems.Bounce(src.PTX, dir, out, bounceExt(mp3), step)
		if err != nil {
			return src.Note + "No bounce made:\n" + err.Error(), ""
		}
		openPath(r.Files[0])
		return src.Note + r.Text, ""
	})
	return "Bouncing..."
}

// loadFLP opens an FL Studio project: it is prepared once, then used like a session.
func (a *App) loadFLP(p string) Loaded {
	missing, all, err := convert.MissingSounds(p)
	if err != nil {
		return Loaded{Path: p, Error: "Could not read the project:\n" + err.Error()}
	}
	find := ""
	if missing > 0 {
		find, _ = runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: fmt.Sprintf("%d of %d sounds were not found. Choose the folder that holds them", missing, all), DefaultDirectory: filepath.Dir(p)})
	}
	src, err := convert.OpenFLP(p, find, cacheDir(), func(f float64) { runtime.EventsEmit(a.ctx, "player-progress", f/2) })
	if err != nil {
		return Loaded{Path: p, Error: "Could not open the project:\n" + err.Error()}
	}
	a.src, a.info, a.find = src, nil, find
	addRecent(p)
	return Loaded{Path: p, Name: filepath.Base(p), Summary: src.Note, FL: true, Key: src.PTX, Warn: src.Lacks, HasFL: convert.FindFL() != "", Render: src.Needs && convert.FindFL() != ""}
}

func cacheDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "FLPTX")
}

// RenderFL has FL Studio play the instruments of the open project, each to a file. The project is then opened again.
func (a *App) RenderFL() string {
	src := a.src
	exe := convert.FindFL()
	if src.FLP == "" || exe == "" {
		return "FL Studio was not found on this computer."
	}
	if convert.FLRunning() {
		return "FL Studio is open. Save your work and close it, then try again."
	}
	r, err := runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{Type: runtime.QuestionDialog, Title: "Render with FL Studio",
		Message: "FL Studio will open once and export the instruments of this project one after the other, without effects. This can take a few minutes: let it work.\n\n" +
			"It works on a copy, your project is not touched. If it asks to save changes, answer No.\n\nThe project is opened again after that, and edits made in FLPTX are not kept. Start?",
		Buttons: []string{"Yes", "No"}, DefaultButton: "Yes", CancelButton: "No"})
	if err != nil || r != "Yes" {
		return ""
	}
	a.start("FL Studio is playing the instruments", func(step func(float64)) (string, string) {
		made, all, err := convert.RenderFL(a.ctx, exe, src.FLP, convert.RenderDir(cacheDir(), src.FLP), step)
		if err != nil {
			return "Nothing rendered:\n" + err.Error(), ""
		}
		if made < all {
			return fmt.Sprintf("FL Studio made %d of the %d sounds. The others are silent or were not exported.", made, all), ""
		}
		return fmt.Sprintf("FL Studio made the %d sounds.", made), ""
	})
	return "FL Studio is playing the instruments..."
}

// StemsFL exports the tracks twice: dry, as ExportStems does, and with their effects, played by FL Studio.
func (a *App) StemsFL(edited bool) string {
	src := a.src
	exe := convert.FindFL()
	if src.FLP == "" || exe == "" {
		return "FL Studio was not found on this computer."
	}
	if convert.FLRunning() {
		return "FL Studio is open. Save your work and close it, then try again."
	}
	out, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Where should the stems folder go?", DefaultDirectory: filepath.Dir(src.FLP), CanCreateDirectories: true})
	if err != nil || out == "" {
		return ""
	}
	r, err := runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{Type: runtime.QuestionDialog, Title: "Stems, dry and with effects",
		Message: "FL Studio will open and play every track with its effects, one after the other. This can take several minutes: let it work.\n\n" +
			"It works on a copy, your project is not touched. If it asks to save changes, answer No.\n\nStart?",
		Buttons: []string{"Yes", "No"}, DefaultButton: "Yes", CancelButton: "No"})
	if err != nil || r != "Yes" {
		return ""
	}
	var edit func(*ptx.PTXAudio)
	if p := a.thePlayer(); edited && p != nil {
		edit = p.ApplyTo
	}
	find := a.find
	a.start("FL Studio is playing the stems", func(step func(float64)) (string, string) {
		name := strings.TrimSuffix(filepath.Base(src.PTX), filepath.Ext(src.PTX))
		dir := filepath.Join(out, name+" - stems")
		renders := ""
		if src.Needs { // the instruments are missing from the dry ones: they are made in the same go
			renders = convert.RenderDir(cacheDir(), src.FLP)
		}
		wet, err := convert.RenderStems(a.ctx, exe, src.FLP, renders, filepath.Join(cacheDir(), "stems-work"), filepath.Join(dir, "With effects"), func(f float64) { step(.8 * f) })
		if err != nil {
			return "No stems with effects:\n" + err.Error(), ""
		}
		now, note := src, ""
		if src.Needs && edit == nil {
			if s, err := convert.OpenFLP(src.FLP, find, cacheDir(), nil); err == nil {
				now = s
			}
		} else if src.Needs {
			note = "\nThe dry stems have your changes, but not the instruments FL Studio played: open the project again for those.\n"
		}
		res, err := stems.Export(now.PTX, convert.AudioDirFor(now.PTX, ""), out, edit, func(f float64) { step(.8 + .2*f) })
		if err != nil {
			return wet + "\nNo dry stems:\n" + err.Error(), ""
		}
		openPath(dir)
		return "DRY " + res.Text + note + "\n" + wet, ""
	})
	return "FL Studio is playing the stems..."
}

// ToProTools writes the open FL Studio project as a Pro Tools session, with the changes made in the editor when
// edited is set.
func (a *App) ToProTools(edited bool) string {
	src, find := a.src, a.find
	if src.FLP == "" && !src.Project {
		return "Open an FL Studio project first."
	}
	edited = edited || src.Project
	var edit func(*ptx.PTXAudio)
	if edited {
		a.mu.Lock()
		p := a.player
		a.mu.Unlock()
		if p == nil || !strings.HasPrefix(a.playerFor, src.PTX+"|") {
			return "Open the project in the editor first."
		}
		edit = p.ApplyTo
	}
	out, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Where should the Pro Tools session go? A folder is made for it", DefaultDirectory: filepath.Dir(src.Given()), CanCreateDirectories: true})
	if err != nil || out == "" {
		return ""
	}
	a.start("Making the Pro Tools session", func(step func(float64)) (string, string) {
		var session, text string
		var err error
		if edited {
			name := strings.TrimSuffix(filepath.Base(src.PTX), filepath.Ext(src.PTX)) + " - edited"
			if src.Project {
				name = strings.TrimSuffix(name, " - edited") + " - Pro Tools"
			}
			session, text, err = convert.SaveSession(src.PTX, convert.AudioDirFor(src.PTX, ""), out, name, edit, step)
		} else {
			session, text, err = convert.ToPTX(src.FLP, find, convert.RenderDir(cacheDir(), src.FLP), out, step)
		}
		if err != nil {
			return "No Pro Tools session made:\n" + err.Error(), ""
		}
		midi := strings.TrimSuffix(session, filepath.Ext(session)) + " - notes.mid"
		if ok, err := convert.WriteNotes(src.PTX, edit, midi); err != nil {
			text += "\nThe notes could not be written as MIDI: " + err.Error() + "\n"
		} else if ok {
			text += "\nThe notes are in " + filepath.Base(midi) + ", next to the session: File, Import, MIDI in Pro Tools.\n"
		}
		if a.cfg.OpenFolder {
			reveal(session)
		}
		return text, ""
	})
	return "Making the Pro Tools session..."
}

// ConvertFolder converts every session of a folder, each project next to its session.
func (a *App) ConvertFolder() string {
	root, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose a folder: every Pro Tools session in it is converted"})
	if err != nil || root == "" {
		return ""
	}
	list, err := convert.FindSessions(root)
	if err != nil {
		return "Nothing to convert in\n" + root + ":\n" + err.Error()
	}
	s := a.cfg
	mode := "Tracks + effects"
	if !s.Mixer {
		mode = "Tracks only"
	}
	ans, _ := runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{Type: runtime.QuestionDialog, Title: "FLPTX",
		Message: fmt.Sprintf("%d sessions found. Convert them all (%s)?\n\nEach FL Studio project is saved next to its session.", len(list), mode),
		Buttons: []string{"Yes", "No"}, DefaultButton: "Yes", CancelButton: "No"})
	if ans != "Yes" && ans != "Ok" && ans != "OK" {
		return ""
	}
	a.start("Converting", func(step func(float64)) (string, string) {
		var head, details strings.Builder
		okN := 0
		for i, p := range list {
			folder := filepath.Dir(p)
			job := convert.Job{PTX: p, Folder: folder, AudioDir: convert.AudioDirFor(p, folder), Out: strings.TrimSuffix(p, filepath.Ext(p)) + s.Suffix()}
			r := convert.Run(job, s, func(f float64) { step((float64(i) + f) / float64(len(list))) })
			rel, _ := filepath.Rel(root, p)
			switch {
			case r.Flp != "" && strings.Contains(r.Text, "No audio added"):
				fmt.Fprintf(&head, "  NO AUDIO  %s  (tempo only: its WAV files were not found)\n", rel)
			case r.Flp != "":
				okN++
				fmt.Fprintf(&head, "  OK        %s\n", rel)
			default:
				fmt.Fprintf(&head, "  FAILED    %s\n", rel)
			}
			fmt.Fprintf(&details, "%s\n%s\n%s\n", strings.Repeat("=", 70), rel, r.Text)
		}
		if s.OpenFolder {
			openPath(root)
		}
		return fmt.Sprintf("%d of %d sessions converted.\n\nFOLDER: %s\n%d sessions, %s\n\n", okN, len(list), root, len(list), mode) +
			head.String() + "\n" + details.String(), ""
	})
	return fmt.Sprintf("Converting %d sessions...", len(list))
}

// InfoPage is one page of the Info tab. Files maps a line of Text to the audio file it is about.
type InfoPage struct {
	Text  string
	Files map[int]string
	Error string
}

// Info returns a page of the Info tab: 0 overview, 1 mixer, 2 audio files, 3 unused takes.
func (a *App) Info(page int) InfoPage {
	if a.src.PTX == "" {
		return InfoPage{Error: "Choose a .ptx file or a project folder first."}
	}
	a.infoMu.Lock()
	defer a.infoMu.Unlock()
	if a.info == nil {
		in, err := ptx.Inspect(a.src.PTX, convert.AudioDirFor(a.src.PTX, a.src.Folder))
		if err != nil {
			return InfoPage{Error: "Could not read the session:\n" + err.Error()}
		}
		a.info = in
	}
	switch page {
	case 1:
		return InfoPage{Text: report.Mixer(a.info)}
	case 2:
		return InfoPage{Text: report.Files(a.info)}
	case 3:
		t, f := report.TakesIndex(a.info)
		return InfoPage{Text: t, Files: f}
	}
	return InfoPage{Text: report.Overview(a.info)}
}

// Plugins lists every plug-in of the session, for the Plug-ins page.
func (a *App) Plugins() []report.PluginRow {
	if a.info == nil {
		if r := a.Info(0); r.Error != "" {
			return nil
		}
	}
	return report.Plugins(a.info, flp.ParsePluginMode(a.cfg.Plugins))
}

// MixerStrips returns the session's mixer, strip by strip, for the visual mixer.
func (a *App) MixerStrips() []report.Strip {
	if a.info == nil {
		if r := a.Info(1); r.Error != "" {
			return nil
		}
	}
	return report.MixerStrips(a.info, flp.ParsePluginMode(a.cfg.Plugins))
}

// OpenTake opens an audio file of the session in the usual player.
func (a *App) OpenTake(name string) string {
	if a.info == nil || a.info.AudioDir == "" {
		return "File not found: " + name
	}
	p := ptx.FindAudioFile(a.info.AudioDir, name)
	if p == "" {
		return "File not found: " + name
	}
	openPath(p)
	return "Opened in your player: " + name
}

// SaveReport writes the whole Info report as a text file.
func (a *App) SaveReport() string {
	if a.info == nil {
		return ""
	}
	p := a.info.Path
	out, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Save the report", DefaultDirectory: filepath.Dir(p),
		DefaultFilename: strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)) + " - report.txt",
		Filters:         []runtime.FileFilter{{DisplayName: "Text file (*.txt)", Pattern: "*.txt"}}})
	if err != nil || out == "" {
		return ""
	}
	if err := os.WriteFile(out, []byte("\ufeff"+report.Full(a.info, version)), 0o644); err != nil {
		return "Could not save the report: " + err.Error()
	}
	if a.cfg.OpenFolder {
		reveal(out)
	}
	return "Report saved: " + out
}

// PlayerResult is the timeline of the session in the player, or why it could not open.
type PlayerResult struct {
	View  stems.PlayerView
	Error string
}

// PlayerOpen renders the current session for the player (once per session).
func (a *App) PlayerOpen() PlayerResult {
	if a.src.PTX == "" {
		return PlayerResult{Error: "Choose a .ptx file or a project folder first."}
	}
	key := a.src.PTX + "|" + a.src.Folder
	a.mu.Lock()
	if a.player != nil && a.playerFor == key {
		p := a.player
		a.mu.Unlock()
		return PlayerResult{View: p.View()}
	}
	a.mu.Unlock()
	dir := convert.AudioDirFor(a.src.PTX, a.src.Folder)
	if dir == "" {
		dir, _ = runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "No Audio Files folder found. Choose the folder with the WAV files"})
		if dir == "" {
			return PlayerResult{Error: "No Audio Files folder: nothing to play."}
		}
	}
	p, err := stems.OpenPlayer(a.src.PTX, dir, func(f float64) { runtime.EventsEmit(a.ctx, "player-progress", f) })
	if err != nil {
		return PlayerResult{Error: "Could not open the session in the player:\n" + err.Error()}
	}
	a.mu.Lock()
	a.player, a.playerFor, a.editsFile = p, key, a.editsPath()
	a.mu.Unlock()
	return PlayerResult{View: p.View()}
}

func (a *App) thePlayer() *stems.Player {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.player
}

// PlayerChunk is n frames of the mix from frame pos.
func (a *App) PlayerChunk(pos, n int) stems.PlayerChunk {
	if p := a.thePlayer(); p != nil {
		return p.Chunk(int64(pos), n)
	}
	return stems.PlayerChunk{}
}

// PlayerListen chooses the tracks that are heard for now. None: back to the mix.
func (a *App) PlayerListen(on []bool) {
	if p := a.thePlayer(); p != nil {
		p.Listen(on)
	}
}

// PlayerPeaks gives the waveforms of the sources that came without.
func (a *App) PlayerPeaks(src []int) [][]string {
	if p := a.thePlayer(); p != nil {
		return p.Peaks(src)
	}
	return nil
}

// PlayerSet changes a track's mute, solo, volume (dB) and pan.
func (a *App) PlayerSet(track int, mute, solo bool, vol, pan float64) {
	if p := a.thePlayer(); p != nil {
		p.Set(track, mute, solo, vol, pan)
	}
}

// PlayerBus changes a bus or master: its mute and volume (dB).
func (a *App) PlayerBus(i int, mute bool, vol float64) {
	if p := a.thePlayer(); p != nil {
		p.SetBus(i, mute, vol)
	}
}

// PlayerClips replaces the clips of a track, after an edit.
func (a *App) PlayerClips(track int, clips []stems.PlayerClip) {
	if p := a.thePlayer(); p != nil {
		p.SetClips(track, clips)
	}
}

// editsPath is where the edits of the current session are kept: not next to it, so nothing
// is written in the user's folders. A session saved again since starts afresh.
func (a *App) editsPath() string {
	st, err := os.Stat(a.src.PTX)
	set := convert.SettingsPath()
	if err != nil || set == "" {
		return ""
	}
	h := sha256.Sum256([]byte(fmt.Sprint(a.src.PTX, "|", st.Size(), "|", st.ModTime().UnixNano())))
	return filepath.Join(filepath.Dir(set), "edits", fmt.Sprintf("%x.json", h[:12]))
}

// PlayerEdits gives the edits kept for this session, "" when there are none.
func (a *App) PlayerEdits() string {
	if a.src.Project {
		return ""
	}
	b, err := os.ReadFile(a.editsFile)
	if err != nil {
		return ""
	}
	return string(b)
}

// PlayerSaveEdits keeps the edits of this session; "" forgets them.
func (a *App) PlayerSaveEdits(edits string) {
	if a.src.Project { // they are in the project itself
		return
	}
	p := a.editsFile // the open player's: another session may have been chosen since
	if p == "" {
		return
	}
	if edits == "" {
		os.Remove(p)
		return
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	if os.WriteFile(p+".part", []byte(edits), 0o644) == nil {
		os.Rename(p+".part", p)
	}
}

// PlayerBounce saves the mix as the player plays it now, between two samples (0, 0: all of it).
func (a *App) PlayerBounce(from, to int, mp3 bool) string {
	a.mu.Lock()
	p := a.player
	a.mu.Unlock()
	if p == nil || a.src.PTX == "" {
		return "Open a session in the player first."
	}
	ext := bounceExt(mp3)
	name := stems.BounceName(a.src.PTX, filepath.Dir(a.src.Given()), ext)
	out, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Save the mix", DefaultDirectory: filepath.Dir(a.src.Given()),
		DefaultFilename: name, Filters: []runtime.FileFilter{{DisplayName: strings.ToUpper(ext[1:]), Pattern: "*" + ext}}})
	if err != nil || out == "" {
		return ""
	}
	if !strings.HasSuffix(strings.ToLower(out), ext) {
		out += ext
	}
	if err := p.Bounce(out, int64(from), int64(to), func(f float64) { runtime.EventsEmit(a.ctx, "player-progress", f) }); err != nil {
		return "Could not save the mix: " + err.Error()
	}
	reveal(out)
	return "Saved " + out
}

// AudioFiles lists the session's audio files, for the Audio files page.
func (a *App) AudioFiles() []report.FileRow {
	if a.Info(0).Error != "" {
		return nil
	}
	return report.FileRows(a.info)
}

// Recent is a session opened before.
type Recent struct{ Path, Name, Dir string }

func recentPath() string {
	set := convert.SettingsPath()
	if set == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(set), "recent.json")
}

// Recents lists the last sessions that are still there, the newest first.
func (a *App) Recents() []Recent {
	var list []string
	b, err := os.ReadFile(recentPath())
	if err != nil || json.Unmarshal(b, &list) != nil {
		return nil
	}
	var out []Recent
	for _, p := range list {
		if _, err := os.Stat(p); err == nil {
			out = append(out, Recent{p, strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)), filepath.Dir(p)})
		}
	}
	return out
}

func addRecent(p string) {
	f := recentPath()
	if f == "" {
		return
	}
	var list []string
	if b, err := os.ReadFile(f); err == nil {
		json.Unmarshal(b, &list)
	}
	n := []string{p}
	for _, x := range list {
		if x != p && len(n) < 12 {
			n = append(n, x)
		}
	}
	os.MkdirAll(filepath.Dir(f), 0o755)
	b, _ := json.Marshal(n)
	os.WriteFile(f, b, 0o644)
}

func bounceExt(mp3 bool) string {
	if mp3 {
		return ".mp3"
	}
	return ".wav"
}
