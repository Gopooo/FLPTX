// Command flptx-convert is FLPTX without its window: drop files on it, or call it from a terminal or a script.
//
//	song.ptx, a project folder, a .zip  -> an FL Studio project next to it
//	song.flp                            -> a Pro Tools session in a folder next to it
//	song.flptx                          -> a Pro Tools session, or an FL Studio project with -to flp
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/convert"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/stems"
)

var version = "dev"

type options struct {
	settings convert.Settings
	to       string // for .flptx: "ptx" or "flp"
	out      string // "" is next to the file
	sounds   string // where to look for sounds, "" for the usual places
	full     bool   // print the whole report
}

func main() {
	setupConsole()
	fs := flag.NewFlagSet("FLPTX-Convert", flag.ContinueOnError)
	var o options
	effects := fs.Bool("effects", false, "FL Studio project with volumes, buses and effects")
	tracks := fs.Bool("tracks", false, "FL Studio project with the tracks only")
	fl20 := fs.Bool("fl20", false, "project for FL Studio 20")
	fs.StringVar(&o.to, "to", "ptx", "what to make from a .flptx session: ptx or flp")
	fs.StringVar(&o.out, "out", "", "folder for the result (default: next to the file)")
	fs.StringVar(&o.sounds, "sounds", "", "folder with the sounds, when they are not found")
	fs.BoolVar(&o.full, "report", false, "print the whole report")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "FLPTX %s, converter\n\n  FLPTX-Convert [options] file...\n\n.ptx, project folder or .zip: makes an FL Studio project\n.flp: makes a Pro Tools session\n\n", version)
		fs.PrintDefaults()
	}
	var files []string
	for args := os.Args[1:]; len(args) > 0; { // options may come after files
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return
			}
			os.Exit(2)
		}
		if args = fs.Args(); len(args) > 0 {
			files, args = append(files, args[0]), args[1:]
		}
	}
	o.to = strings.ToLower(o.to)
	if (*effects && *tracks) || (o.to != "ptx" && o.to != "flp") {
		fs.Usage()
		os.Exit(2)
	}
	o.settings = convert.LoadSettings(convert.SettingsPath()) // the choices made in FLPTX, when it was used
	if *effects || *tracks {
		o.settings.Mixer = *effects
	}
	o.settings.FL20 = o.settings.FL20 || *fl20

	if len(files) > 0 {
		bad := 0
		for _, f := range files {
			if !one(f, o) {
				bad++
			}
		}
		pause()
		if bad > 0 {
			os.Exit(1)
		}
		return
	}
	fmt.Printf("FLPTX %s, converter\n\n.ptx, project folder or .zip -> FL Studio project\n.flp -> Pro Tools session\n", version)
	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("\nDrag a file here and press Enter (Enter alone to quit): ")
		if !in.Scan() || strings.TrimSpace(in.Text()) == "" {
			return
		}
		one(in.Text(), o)
	}
}

// one converts a file and says how it went.
func one(path string, o options) (ok bool) {
	path = strings.Trim(strings.TrimSpace(path), `"'`)
	fmt.Printf("\n%s\n", path)
	defer func() {
		if e := recover(); e != nil {
			fmt.Printf("\r  FAILED    unexpected error: %v\n", e)
			ok = false
		}
	}()
	list, err := jobs(path, o)
	if err != nil {
		fmt.Println("  FAILED   ", err)
		return false
	}
	ok = true
	for _, j := range list {
		made, text, err := j(bar())
		if onScreen() {
			fmt.Print("\r                    \r")
		}
		switch {
		case err != nil:
			fmt.Println("  FAILED   ", strings.TrimSpace(err.Error()))
			ok = false
		case strings.Contains(text, "No audio added"):
			fmt.Println("  NO AUDIO ", made)
			fmt.Println("            Only the tempo is in it: the Audio Files folder was not found. Put it next to the session, or use -sounds")
			ok = false
		default:
			fmt.Println("  OK       ", made)
		}
		if o.full && text != "" {
			fmt.Printf("\n%s\n", text)
		}
	}
	return ok
}

type job func(progress func(float64)) (made, text string, err error)

// jobs are the conversions a file asks for: one, or one for each session of a folder.
func jobs(path string, o options) ([]job, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, errors.New("this file does not exist")
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	out := o.out
	if out == "" {
		out = filepath.Dir(path)
	} else if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	if out, err = filepath.Abs(out); err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case st.IsDir():
		if l, _ := filepath.Glob(filepath.Join(path, "*"+ptx.ProjectExt)); len(l) == 1 {
			return []job{project(l[0], out, o)}, nil
		}
		l, err := convert.FindSessions(path)
		if err != nil {
			return nil, err
		}
		var js []job
		for _, p := range l {
			to := out
			if o.out == "" {
				to = filepath.Dir(p)
			}
			js = append(js, toFL(p, filepath.Dir(p), to, o))
		}
		if len(js) == 0 {
			return nil, errors.New("no Pro Tools session in this folder")
		}
		return js, nil
	case ext == ".zip":
		dir, err := convert.OpenZip(path)
		if err != nil {
			return nil, err
		}
		return jobs(dir, options{o.settings, o.to, out, o.sounds, o.full})
	case ptx.IsProject(path):
		return []job{project(path, out, o)}, nil
	case ext == ".flp":
		return []job{toPT(path, out, o)}, nil
	case ext == ".ptx":
		return []job{toFL(path, "", out, o)}, nil
	}
	return nil, errors.New("not a .ptx, .flp, .flptx or .zip file")
}

func stem(p string) string { return strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)) }

// free is a name that does not replace a project made before, which may have been worked on since.
func free(p string) string {
	ext := filepath.Ext(p)
	for k, q := 2, p; ; k++ {
		if _, err := os.Lstat(q); os.IsNotExist(err) {
			return q
		}
		q = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(p, ext), k, ext)
	}
}

func toFL(session, folder, out string, o options) job {
	return func(progress func(float64)) (string, string, error) {
		audio := o.sounds
		if audio == "" {
			audio = convert.AudioDirFor(session, folder)
		}
		return result(convert.Run(convert.Job{PTX: session, Folder: folder, AudioDir: audio, Out: free(filepath.Join(out, stem(session)+o.settings.Suffix()))}, o.settings, progress))
	}
}

func result(r convert.Result) (string, string, error) {
	if r.Flp == "" {
		return "", r.Text, errors.New(r.Text)
	}
	return r.Flp, r.Text, nil
}

func toPT(project, out string, o options) job {
	return func(progress func(float64)) (string, string, error) {
		cache, err := os.UserCacheDir()
		if err != nil {
			cache = os.TempDir()
		}
		cache = filepath.Join(cache, "FLPTX")
		made, text, err := convert.ToPTX(project, o.sounds, convert.RenderDir(cache, project), out, func(f float64) { progress(f * .8) })
		if err != nil {
			return "", text, err
		}
		if src, err := convert.OpenFLP(project, o.sounds, cache, func(f float64) { progress(.8 + f*.2) }); err == nil { // its notes, as MIDI
			midi := strings.TrimSuffix(made, filepath.Ext(made)) + " - notes.mid"
			if ok, _ := convert.WriteNotes(src.PTX, nil, midi); ok {
				text += "\nThe notes are in " + filepath.Base(midi) + ", next to the session.\n"
			}
		}
		return made, text, nil
	}
}

func project(path, out string, o options) job {
	return func(progress func(float64)) (string, string, error) {
		audio := convert.AudioDirFor(path, "")
		p, err := stems.OpenPlayer(path, audio, func(f float64) { progress(f / 2) })
		if err != nil {
			return "", "", err
		}
		step := func(f float64) { progress(.5 + f/2) }
		if o.to == "ptx" {
			return convert.SaveSession(path, audio, out, stem(path)+" - Pro Tools", p.ApplyTo, step)
		}
		s := o.settings
		s.AllTracks = true
		return result(convert.Run(convert.Job{PTX: path, AudioDir: audio, Out: free(filepath.Join(out, stem(path)+".flp")), Edit: p.ApplyTo}, s, step))
	}
}

// bar prints the progress on one line, when someone is there to read it.
func bar() func(float64) {
	if !onScreen() {
		return func(float64) {}
	}
	last := -1
	return func(f float64) {
		if n := int(min(1, f) * 100); n > last {
			last = n
			fmt.Printf("\r  %3d %%", n)
		}
	}
}

func onScreen() bool {
	st, err := os.Stdout.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
