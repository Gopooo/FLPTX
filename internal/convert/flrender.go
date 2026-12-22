package convert

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/stretch"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// Only FL Studio has the sound of its instruments and of its effects. FLPTX asks it for them: it writes a copy of
// the project where each channel, or track, plays the whole song alone, one after the other, and has FL Studio
// export it with its command line (/R /Ewav /F<folder>). The long file is then cut.

// RenderDir is where the sounds FL Studio made for a project are kept, for this state of the project.
func RenderDir(cache, flpPath string) string {
	st, err := os.Stat(flpPath)
	if err != nil {
		return ""
	}
	h := sha256.Sum256([]byte(fmt.Sprint(flpPath, "|", st.Size(), "|", st.ModTime().UnixNano())))
	return filepath.Join(cache, fmt.Sprintf("render-%x", h[:8]))
}

func renderFile(dir string, channel int) string {
	return filepath.Join(dir, fmt.Sprintf("channel_%d.wav", channel))
}

// rendered describes the files of a folder of RenderDir, to know when they change.
func rendered(dir string) string {
	l, _ := filepath.Glob(filepath.Join(dir, "channel_*.wav"))
	var s strings.Builder
	for _, f := range l {
		if st, err := os.Stat(f); err == nil {
			fmt.Fprint(&s, filepath.Base(f), st.Size(), st.ModTime().UnixNano(), ";")
		}
	}
	return s.String()
}

// job is one project for FL Studio to export.
type job struct {
	project []byte
	segs    []flp.Segment
	ends    []int // where each stops, in ticks from its start
	dry     bool
}

// tail is what is kept after the end of the song, in seconds, for what still rings.
const tail = 12

// songEnd is where the last clip of the playlist ends, in ticks.
func songEnd(p *flp.Project) int {
	sec := 60 / p.BPM / float64(p.PPQ)
	end := 0
	for _, t := range p.Pats {
		end = max(end, t.Start+t.To-t.From)
	}
	for _, it := range p.Items {
		end = max(end, int(math.Ceil((it.Start+it.Length)/sec)))
	}
	return end
}

// runFL has FL Studio (exe) export the jobs in one go, and gives each segment to take: file is the long sound, the
// segment is at a and has n samples.
func runFL(ctx context.Context, exe string, p *flp.Project, jobs []job, dir string, progress func(float64), take func(job, seg int, file *wav.File, a int64, n int) error) error {
	if strings.ContainsAny(dir, ` "`) { // FL Studio does not take a space in a path
		return fmt.Errorf("FL Studio cannot export to a folder with a space in its name: %s", dir)
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	sec := 60 / p.BPM / float64(p.PPQ)
	bar := 4 * p.PPQ
	step := (songEnd(p) + int(tail/sec) + bar) / bar * bar
	each := max(1, int(5400/(float64(step)*sec))) // no more than an hour and a half in a file
	type file struct {
		job, first, count int
		path              string
		long              float64 // seconds it must have
	}
	var files []file
	total := 0.0
	for j, x := range jobs {
		for a := 0; a < len(x.segs); a += each {
			b := min(len(x.segs), a+each)
			d, err := p.Sequence(x.project, x.segs[a:b], step, x.dry)
			if err != nil {
				return err
			}
			f := file{j, a, b - a, filepath.Join(dir, fmt.Sprintf("flptx_%d_%d.wav", j, a)), float64((b-a-1)*step+x.ends[b-1]) * sec}
			if err = os.WriteFile(strings.TrimSuffix(f.path, ".wav")+".flp", d, 0o644); err != nil {
				return err
			}
			files = append(files, f)
			total += float64((b-a)*step) * sec
		}
	}
	cmd := exec.Command(exe)
	flCommand(cmd, exe, dir)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("FL Studio did not start: %w", err)
	}
	gone := make(chan struct{})
	go func() { cmd.Wait(); close(gone) }()
	// it may stay open and ask whether to save, or hand the work to another copy of itself: what counts is the files
	last, since := int64(-1), time.Now()
	for {
		size, done := int64(0), 0
		for _, f := range files {
			st, err := os.Stat(f.path)
			if err != nil {
				continue
			}
			size += st.Size()
			if w, err := wav.Open(f.path); err == nil && float64(w.Frames)/float64(w.Rate) >= f.long-.1 {
				done++
			}
		}
		if size != last {
			last, since = size, time.Now()
		}
		progress(.9 * math.Min(1, float64(size)/(total*44100*6)))
		wait, closed := renderPatience, false
		select {
		case <-gone:
			wait, closed = renderPause*4, true
		default:
		}
		if quiet := time.Since(since); done == len(files) && (closed || quiet > renderPause*4) || quiet > wait {
			break
		}
		select {
		case <-ctx.Done():
			return errors.New("stopped. FL Studio may still be open: close it without saving")
		case <-time.After(renderPause):
		}
	}
	made := 0
	for _, f := range files {
		w, err := wav.Open(f.path)
		if err != nil {
			continue
		}
		at := func(i int) int64 { return int64(math.Round(float64(i*step) * sec * float64(w.Rate))) }
		for i := 0; i < f.count; i++ {
			a, b := at(i), min(at(i+1), w.Frames)
			if b <= a {
				continue
			}
			if err = take(f.job, f.first+i, w, a, int(b-a)); err != nil {
				return err
			}
			made++
		}
	}
	if made == 0 {
		return errors.New("FL Studio exported nothing. If it shows a message, note what it says")
	}
	progress(1)
	return nil
}

// how often the files are looked at, and how long FL Studio may take without writing anything
var renderPause, renderPatience = time.Second, 15 * time.Minute

func readFLP(path string) ([]byte, *flp.Project, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	p, err := flp.ReadProject(raw)
	return raw, p, err
}

// dryJob is the channels that play notes, without effects.
func dryJob(raw []byte, p *flp.Project) (j job, channels []int) {
	j = job{project: raw, dry: true}
	for _, x := range parts(p) {
		j.segs = append(j.segs, flp.Segment{Channel: x.channel})
		j.ends = append(j.ends, x.clips[len(x.clips)-1].end)
		channels = append(channels, x.channel)
	}
	return j, channels
}

// keepChannel writes what FL Studio made of a channel where addNotes looks for it. It tells whether it has a sound.
func keepChannel(dir string, channel int, w *wav.File, a int64, n int) (bool, error) {
	d, err := w.Read(a, n)
	if err != nil {
		return false, err
	}
	for len(d) > 0 && peak(d[len(d)-w.Channels:]) < 1e-5 {
		d = d[:len(d)-w.Channels]
	}
	if len(d) == 0 {
		return false, nil
	}
	return true, wav.WriteFloat(renderFile(dir, channel), w.Rate, w.Channels, d)
}

// RenderFL has FL Studio (exe) play every channel of a project that plays notes, each to a file of dir. It returns
// how many have a sound, out of how many.
func RenderFL(ctx context.Context, exe, flpPath, dir string, progress func(float64)) (made, all int, err error) {
	raw, p, err := readFLP(flpPath)
	if err != nil {
		return 0, 0, err
	}
	j, channels := dryJob(raw, p)
	if len(channels) == 0 {
		return 0, 0, errors.New("the project plays no notes")
	}
	if err = os.RemoveAll(dir); err != nil {
		return 0, 0, err
	}
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return 0, 0, err
	}
	err = runFL(ctx, exe, p, []job{j}, dir+"-work", progress, func(_, seg int, w *wav.File, a int64, n int) error {
		ok, err := keepChannel(dir, channels[seg], w, a, n)
		if ok {
			made++
		}
		return err
	})
	keepLast(filepath.Dir(dir), "render-*", 6)
	return made, len(channels), err
}

// stemPart is a track of the stems with effects.
type stemPart struct {
	name string
	seg  flp.Segment
	end  int
}

// stemParts lists the tracks of a project that are heard: the audio clips of a playlist line that go to the same
// mixer track, and each channel that plays notes.
func stemParts(p *flp.Project) (l []stemPart) {
	sec := 60 / p.BPM / float64(p.PPQ)
	type key struct{ track, insert int }
	at := map[key]int{}
	only := map[key]string{} // the sound, when there is one only
	lines := map[int]int{}
	for _, it := range p.Items {
		c := p.Channels[it.Channel]
		if it.Muted || c.Off || p.Tracks[it.Track].Off || p.Inserts[c.Insert].Off {
			continue
		}
		k := key{it.Track, c.Insert}
		i, ok := at[k]
		if !ok {
			i = len(l)
			at[k], only[k] = i, c.Name
			lines[it.Track]++
			l = append(l, stemPart{seg: flp.Segment{Channel: -1}})
		}
		if only[k] != c.Name {
			only[k] = ""
		}
		l[i].seg.Items = append(l[i].seg.Items, it.Raw)
		l[i].end = max(l[i].end, int(math.Ceil((it.Start+it.Length)/sec)))
	}
	for k, i := range at {
		n := strings.TrimSpace(p.Tracks[k.track].Name)
		if n == "" && k.insert > 0 {
			n = strings.TrimSpace(p.Inserts[k.insert].Name)
		}
		if n == "" {
			n = strings.TrimSpace(only[k])
		}
		if n == "" {
			n = fmt.Sprintf("Track %d", k.track)
		}
		if lines[k.track] > 1 && k.insert > 0 && p.Inserts[k.insert].Name == "" {
			n += fmt.Sprintf(" - Insert %d", k.insert)
		}
		l[i].name = n
	}
	for _, x := range parts(p) {
		c := p.Channels[x.channel]
		if c.Off || p.Inserts[c.Insert].Off {
			continue
		}
		n := strings.TrimSpace(c.Name)
		if n == "" {
			n = fmt.Sprintf("Channel %d", x.channel+1)
		}
		l = append(l, stemPart{name: n, seg: flp.Segment{Channel: x.channel}, end: x.clips[len(x.clips)-1].end})
	}
	return l
}

// RenderStems has FL Studio play every track of a project with the effects of its mixer track, to one file each in
// out: all start at the beginning of the song and have the same length. The effects of the master are left out.
// When renders is not "", what RenderFL makes is made too, in the same go. It returns what to tell the user.
func RenderStems(ctx context.Context, exe, flpPath, renders, work, out string, progress func(float64)) (string, error) {
	raw, p, err := readFLP(flpPath)
	if err != nil {
		return "", err
	}
	l := stemParts(p)
	if len(l) == 0 {
		return "", errors.New("the project plays nothing")
	}
	wet := job{project: raw}
	for _, x := range l {
		wet.segs, wet.ends = append(wet.segs, x.seg), append(wet.ends, x.end)
	}
	jobs := []job{wet}
	var channels []int
	if renders != "" {
		var dry job
		if dry, channels = dryJob(raw, p); len(channels) > 0 {
			jobs = append(jobs, dry)
			if err = os.RemoveAll(renders); err != nil {
				return "", err
			}
			if err = os.MkdirAll(renders, 0o755); err != nil {
				return "", err
			}
		}
	}
	if err = os.MkdirAll(out, 0o755); err != nil {
		return "", err
	}
	const sr = ptx.SessionRate
	length := int(math.Round((float64(songEnd(p))*60/p.BPM/float64(p.PPQ) + tail) * sr))
	var rows, silent, loud []string
	names := map[string]int{}
	err = runFL(ctx, exe, p, jobs, work, progress, func(j, seg int, w *wav.File, a int64, n int) error {
		if j == 1 {
			_, err := keepChannel(renders, channels[seg], w, a, n)
			return err
		}
		d, err := w.Read(a, n)
		if err != nil {
			return err
		}
		name := safeName(l[seg].name)
		if r := []rune(name); len(r) > 80 { // Windows does not take long paths
			name = strings.TrimSpace(string(r[:80]))
		}
		if names[strings.ToLower(name)]++; names[strings.ToLower(name)] > 1 {
			name = fmt.Sprintf("%s.%d", name, names[strings.ToLower(name)])
		}
		if peak(d) < 1e-5 {
			silent = append(silent, name)
			return nil
		}
		s := &wav.Sound{Rate: w.Rate, Channels: w.Channels, Data: d}
		if s.Channels > 2 {
			s = firstTwo(s)
		}
		if s.Rate != sr {
			s = &wav.Sound{Rate: sr, Channels: s.Channels, Data: stretch.Rate(s.Data, s.Channels, s.Rate, sr)}
		}
		if peak(s.Data) > .999 {
			loud = append(loud, name)
		}
		d = make([]float32, length*s.Channels)
		copy(d, s.Data)
		f := fmt.Sprintf("%02d %s.wav", len(rows)+1, name)
		rows = append(rows, "  "+f)
		return wav.Write24(filepath.Join(out, f), sr, s.Channels, d)
	})
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("WITH EFFECTS, played by FL Studio: %d files in\n%s\n\n%s\n\nThey have the effects, the levels and the pan of their mixer tracks. The effects of the master are left out, and changes made in FLPTX are not in them.\n", len(rows), out, strings.Join(rows, "\n"))
	if len(silent) > 0 {
		text += "\nSilent, no file: " + strings.Join(head(silent, 12), ", ") + "\n"
	}
	if len(loud) > 0 {
		text += "\nAt full level, they may be cut off: " + strings.Join(head(loud, 12), ", ") + "\n"
	}
	return text, nil
}
