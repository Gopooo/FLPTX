package convert

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/mp3"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/sound"
	"github.com/alengaa/ptx-to-flp/internal/stretch"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// ToPTX writes the audio of an FL Studio project as a Pro Tools session: outDir/<project>/<project>.ptx with
// its own copies of the sounds in Audio Files. The project and its sounds are not changed. find is a folder to
// look in, with those inside it, for the sounds that are not where the project says; it may be "".
func ToPTX(flpPath, find, renders, outDir string, progress func(float64)) (session, report string, err error) {
	return toPTX(flpPath, find, renders, outDir, false, progress)
}

// soundFolder is the Audio Files folder of a session being written.
type soundFolder struct {
	dir   string
	light bool // for FLPTX itself: files that need no change are not copied when it can be avoided
	files []ptx.NewFile
	used  map[string]bool
	taken map[ptx.FileID]bool
	// from is the file the next sounds come from; created has its date for each of them.
	from    string
	created map[string]time.Time
	sources map[string]time.Time
}

func newSoundFolder(dir string, light bool) *soundFolder {
	return &soundFolder{dir: dir, light: light, used: map[string]bool{}, taken: map[ptx.FileID]bool{}, created: map[string]time.Time{}, sources: map[string]time.Time{}}
}

// add puts a sound in the folder: a copy of copyOf, or s when it is "".
func (f *soundFolder) add(stem string, s *wav.Sound, copyOf string) (int, error) {
	stem = safeName(stem)
	n := stem
	for k := 2; f.used[strings.ToLower(n)]; k++ {
		n = fmt.Sprintf("%s_%d", stem, k)
	}
	f.used[strings.ToLower(n)] = true
	to := filepath.Join(f.dir, n+".wav")
	var err error
	switch {
	case copyOf == "":
		err = wav.Write24(to, s.Rate, s.Channels, s.Data)
	case f.light && os.Link(copyOf, to) == nil: // the same file under a second name; it is only read
	default:
		var b []byte
		if b, err = os.ReadFile(copyOf); err == nil {
			err = os.WriteFile(to, b, 0o644)
		}
	}
	if err != nil {
		return 0, err
	}
	var id ptx.FileID
	if !f.light {
		id, err = ptx.NumberWAV(to, f.taken)
		if errors.Is(err, ptx.ErrWAVForm) && copyOf != "" { // write the sound again, in order
			if err = wav.Write24(to, s.Rate, s.Channels, s.Data); err == nil {
				id, err = ptx.NumberWAV(to, f.taken)
			}
		}
		if err != nil {
			return 0, err
		}
	}
	w, err := wav.Open(to)
	if err != nil {
		return 0, err
	}
	st, err := os.Stat(to)
	if err != nil {
		return 0, err
	}
	if o, err := os.Stat(f.from); err == nil {
		f.created[n+".wav"], f.sources[f.from] = o.ModTime(), o.ModTime()
	}
	bits, _, at := w.Layout()
	f.files = append(f.files, ptx.NewFile{Name: n + ".wav", Rate: w.Rate, Channels: w.Channels, Bits: bits, Frames: w.Frames, DataAt: at, Time: st.ModTime(), ID: id})
	return len(f.files) - 1, nil
}

// toPTX does it. With light the session is for FLPTX itself: it goes right in outDir, with the sounds of the
// project that are placed nowhere, and what a session cannot hold in a file next to it.
func toPTX(flpPath, find, renders, outDir string, light bool, progress func(float64)) (session, report string, err error) {
	if progress == nil {
		progress = func(float64) {}
	}
	raw, err := os.ReadFile(flpPath)
	if err != nil {
		return "", "", err
	}
	p, err := flp.ReadProject(raw)
	if err != nil {
		return "", "", err
	}
	where := finder(filepath.Dir(flpPath), find)
	made, err := os.MkdirTemp("", "flptx")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(made)
	notes, err := addNotes(p, where, made, renders, light, func(f float64) { progress(f / 3) })
	if err != nil {
		return "", "", err
	}
	if up := progress; len(notes.files) > 0 {
		progress = func(f float64) { up((1 + 2*f) / 3) }
	}
	if len(p.Items) == 0 {
		if p.Patterns > 0 {
			return "", "", fmt.Errorf("nothing in this project can be played here. Its %d pattern clips are notes: samples not found: %d (%s), instruments only FL Studio can play: %d (%s)", p.Patterns, len(notes.missing), strings.Join(head(notes.missing, 6), ", "), len(notes.needs), strings.Join(head(notes.needs, 6), ", "))
		}
		return "", "", errors.New("the playlist holds no audio clip")
	}
	name := safeName(strings.TrimSuffix(filepath.Base(flpPath), filepath.Ext(flpPath)))
	dir := filepath.Join(outDir, name+" - Pro Tools")
	for n := 2; ; n++ {
		if _, e := os.Stat(dir); e != nil {
			break
		}
		dir = filepath.Join(outDir, fmt.Sprintf("%s - Pro Tools %d", name, n))
	}
	if light {
		dir = outDir
	}
	audio := filepath.Join(dir, "Audio Files")

	// one sound at a time: each is read once, and gives one file, or one per clip that has a fade or a level
	type use struct {
		items     []int
		path, id  string
		time      flp.Stretch
		stretched bool
		ready     chan struct{}
		snd       *wav.Sound
		asIs      string
		kind, how string
		err       error
	}
	var order []string
	sounds := map[string]*use{}
	var missing, stretched []string
	seenMissing, seenStretched := map[string]bool{}, map[int]bool{}
	for i, it := range p.Items {
		c := p.Channels[it.Channel]
		path := notes.files[it.Channel]
		if path == "" {
			path = where(c.Sample)
		}
		if path == "" {
			if b := winBase(c.Sample); !seenMissing[b] {
				seenMissing[b] = true
				missing = append(missing, b)
			}
			continue
		}
		if c.Stretched && c.Cents != 0 && c.Kind == 4 && !seenStretched[it.Channel] {
			seenStretched[it.Channel] = true
			stretched = append(stretched, c.Name)
		}
		id := path
		if c.Stretched {
			id = fmt.Sprint(path, "|", c.Time)
		}
		s := sounds[id]
		if s == nil {
			s = &use{path: path, id: id, time: c.Time, stretched: c.Stretched}
			sounds[id] = s
			order = append(order, id)
		}
		s.items = append(s.items, i)
	}
	for _, m := range notes.missing {
		if !seenMissing[m] {
			seenMissing[m] = true
			missing = append(missing, m)
		}
	}
	if len(order) == 0 {
		return "", "", fmt.Errorf("none of the %d sounds of the project were found:\n  %s", len(missing), strings.Join(head(missing, 12), "\n  "))
	}
	if err := os.MkdirAll(audio, 0o755); err != nil {
		return "", "", err
	}
	ns := ptx.NewSession{Name: name, BPM: p.BPM}
	if ns.Folder, err = filepath.Abs(dir); err != nil {
		return "", "", err
	}
	type placed struct {
		ptx.NewClip
		stereo bool
	}
	clips := map[int]placed{}
	folder := newSoundFolder(audio, light)
	const sr = ptx.SessionRate
	var unread, lost []string // lost are those whose clips are not there
	lost = append(lost, notes.lost...)
	unread = append(unread, notes.lost...)
	resampled := map[int]int{}
	turned := map[string]int{}
	var starts []string
	baked, past := 0, 0
	noted, silent := map[string][]ptx.SideNote{}, map[string]bool{}
	// they are read a few at a time, ahead of their turn
	for _, id := range order {
		sounds[id].ready = make(chan struct{})
	}
	ahead := make(chan struct{}, max(1, min(3, runtime.NumCPU())))
	quit := make(chan struct{})
	defer close(quit)
	go func() {
		for _, id := range order {
			select {
			case ahead <- struct{}{}:
			case <-quit:
				return
			}
			go func(s *use) {
				defer close(s.ready)
				items := s.items
				if s.stretched { // their length says nothing of the file's
					items = nil
				}
				if s.snd, s.asIs, s.kind, s.how, s.err = readSound(s.path, p, items); s.err == nil && s.stretched {
					s.snd, s.asIs = applyStretch(s.snd, s.time), ""
				}
			}(sounds[id])
		}
	}()
	for oi, id := range order {
		progress(float64(oi) / float64(len(order)))
		s := sounds[id]
		<-s.ready
		path := s.path
		folder.from = path
		snd, asIs, kind, how, err := s.snd, s.asIs, s.kind, s.how, s.err
		s.snd = nil
		<-ahead
		if err != nil {
			unread = append(unread, filepath.Base(path)+": "+err.Error())
			lost = append(lost, filepath.Base(path)+" ("+err.Error()+")")
			continue
		}
		if kind != "WAV" {
			turned[kind]++
			if how != "" {
				starts = append(starts, how)
			}
		}
		if snd.Channels > 2 {
			snd, asIs = firstTwo(snd), ""
		}
		if snd.Rate != sr {
			resampled[snd.Rate]++
			snd, asIs = &wav.Sound{Rate: sr, Channels: snd.Channels, Data: stretch.Rate(snd.Data, snd.Channels, snd.Rate, sr)}, ""
		}
		if asIs == "" && peak(snd.Data) > 1 {
			lower(snd.Data, 1/peak(snd.Data))
			unread = append(unread, filepath.Base(path)+": louder than a 24-bit file can hold, turned down")
		}
		stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		whole := -1
		total := int64(snd.Frames())
		for _, i := range s.items {
			it := p.Items[i]
			c := ptx.NewClip{Name: it.Name, Muted: it.Muted, Start: samples(it.Start), Offset: samples(it.Offset)}
			c.Length = min(samples(it.Start+it.Length)-c.Start, total-c.Offset)
			if c.Offset >= total || c.Length < 1 {
				past++
				continue
			}
			if it.FadeIn > 0 || it.FadeOut > 0 || math.Abs(it.Gain-1) > .001 {
				d := append([]float32(nil), snd.Data[c.Offset*int64(snd.Channels):(c.Offset+c.Length)*int64(snd.Channels)]...)
				shape(d, snd.Channels, it)
				if c.File, err = folder.add(stem+" - clip", &wav.Sound{Rate: sr, Channels: snd.Channels, Data: d}, ""); err != nil {
					return "", "", err
				}
				c.Offset = 0
				baked++
			} else {
				if whole < 0 {
					if whole, err = folder.add(stem, snd, asIs); err != nil {
						return "", "", err
					}
					if ch := it.Channel; notes.files[ch] == path {
						noted[folder.files[whole].Name] = notes.notes[ch]
						if notes.silent[ch] {
							silent[folder.files[whole].Name] = true
						}
					}
				}
				c.File = whole
			}
			clips[i] = placed{c, snd.Channels == 2}
		}
	}

	spare := 0
	if light { // recordings that were never placed, or were taken out
		inUse := map[string]bool{}
		for _, path := range order {
			inUse[sounds[path].path] = true
		}
		var ids []int
		for id := range p.Channels {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		for _, id := range ids {
			c := p.Channels[id]
			if c.Kind != 4 || c.Sample == "" {
				continue
			}
			path := where(c.Sample)
			if path == "" || inUse[path] {
				continue
			}
			inUse[path] = true
			folder.from = path
			snd, asIs, _, _, err := readSound(path, p, nil)
			if err != nil || snd.Frames() == 0 {
				continue
			}
			if snd.Channels > 2 {
				snd, asIs = firstTwo(snd), ""
			}
			if snd.Rate != sr {
				snd, asIs = &wav.Sound{Rate: sr, Channels: snd.Channels, Data: stretch.Rate(snd.Data, snd.Channels, snd.Rate, sr)}, ""
			}
			if _, err = folder.add(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), snd, asIs); err != nil {
				return "", "", err
			}
			spare++
		}
	}

	// a Pro Tools track is mono or stereo, has one level, and its clips do not cover each other
	type key struct {
		track, insert int
		stereo, off   bool
		db, pan       float64
	}
	var keys []key
	groups := map[key][]int{}
	for i, it := range p.Items {
		c, ok := clips[i]
		if !ok {
			continue
		}
		ch := p.Channels[it.Channel]
		in := p.Inserts[ch.Insert]
		k := key{track: it.Track, insert: ch.Insert, stereo: c.stereo, off: ch.Off || p.Tracks[it.Track].Off, db: ch.DB, pan: ch.Pan}
		if ch.Insert != 0 {
			k.pan = math.Max(-1, math.Min(1, ch.Pan+in.Pan))
		}
		if !light { // there the mixer tracks are shown as they are
			k.db += p.Inserts[0].DB
			if ch.Insert != 0 {
				k.db += in.DB
				k.off = k.off || in.Off
			}
		}
		k.db = math.Round(k.db*10) / 10
		if groups[k] == nil {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], i)
	}
	if len(keys) == 0 {
		return "", "", fmt.Errorf("none of the sounds could be used:\n  %s", strings.Join(head(unread, 12), "\n  "))
	}
	sort.SliceStable(keys, func(a, b int) bool { return keys[a].track < keys[b].track })
	insertsOf := map[int]int{} // how many mixer tracks a line of the playlist goes to
	seenInsert := map[[2]int]bool{}
	for _, k := range keys {
		if x := [2]int{k.track, k.insert}; !seenInsert[x] {
			seenInsert[x] = true
			insertsOf[k.track]++
		}
	}
	names := map[string]int{strings.ToLower(ptx.MasterTrack): 1}
	side := ptx.Side{App: "FL Studio", Version: p.Version, File: flpPath, To: map[string]string{}, Created: folder.created, Sources: folder.sources,
		Master: ptx.SideBus{DB: p.Inserts[0].DB, Off: p.Inserts[0].Off, Plugins: sidePlugins(p.Inserts[0].Effects)}}
	overlaps, stereoPan, crossed := 0, 0, 0
	var rows strings.Builder
	for _, k := range keys {
		items := groups[k]
		sort.SliceStable(items, func(a, b int) bool { return clips[items[a]].Start < clips[items[b]].Start })
		for n := 1; n < len(items); n++ {
			a, b := clips[items[n-1]], clips[items[n]]
			if done, err := crossfade(&a.NewClip, &b.NewClip, p.Items[items[n-1]], p.Items[items[n]], folder); err != nil {
				return "", "", err
			} else if done {
				clips[items[n-1]], clips[items[n]] = a, b
				crossed++
			}
		}
		var lanes [][]ptx.NewClip
		for _, i := range items {
			c := clips[i].NewClip
			l := 0
			for ; l < len(lanes); l++ {
				last := lanes[l][len(lanes[l])-1]
				if last.Start+last.Length <= c.Start+16 { // rounding is not an overlap
					break
				}
			}
			if l == len(lanes) {
				lanes = append(lanes, nil)
			} else if n := len(lanes[l]) - 1; lanes[l][n].Start+lanes[l][n].Length > c.Start {
				lanes[l][n].Length = c.Start - lanes[l][n].Start
			}
			lanes[l] = append(lanes[l], c)
		}
		overlaps += len(lanes) - 1
		n := p.Tracks[k.track].Name
		if n == "" && k.insert > 0 {
			n = p.Inserts[k.insert].Name
		}
		if n == "" { // one sound: its name; more: the number of the line
			n = p.Channels[p.Items[items[0]].Channel].Name
			for _, i := range items {
				if p.Items[i].Channel != p.Items[items[0]].Channel {
					n = ""
				}
			}
		}
		if n = strings.TrimSpace(n); n == "" {
			n = fmt.Sprintf("Track %d", k.track)
		}
		if insertsOf[k.track] > 1 && k.insert > 0 && p.Inserts[k.insert].Name == "" {
			n += fmt.Sprintf(" - Insert %d", k.insert)
		}
		if k.stereo && k.pan != 0 {
			stereoPan++
		}
		for _, l := range lanes {
			full := n
			for names[strings.ToLower(full)] > 0 {
				names[strings.ToLower(n)]++
				full = fmt.Sprintf("%s.%d", n, names[strings.ToLower(n)])
			}
			names[strings.ToLower(full)]++
			if in := p.Inserts[k.insert]; k.insert > 0 {
				to := fmt.Sprintf("Insert %d", k.insert)
				if in.Name != "" {
					to += ": " + in.Name
				}
				side.To[full] = to
				if !slices.ContainsFunc(side.Buses, func(b ptx.SideBus) bool { return b.Name == to }) {
					side.Buses = append(side.Buses, ptx.SideBus{Name: to, DB: in.DB, Off: in.Off, Plugins: sidePlugins(in.Effects)})
				}
			}
			ns.Tracks = append(ns.Tracks, ptx.NewTrack{Name: full, Stereo: k.stereo, DB: math.Min(12, k.db), Pan: k.pan, Muted: k.off, Clips: l})
			kind, mute := "mono", ""
			if k.stereo {
				kind = "stereo"
			}
			if k.off {
				mute = ", muted"
			}
			fmt.Fprintf(&rows, "  track %d: %s (%s, clips: %d, %+.1f dB%s)\n", len(ns.Tracks), full, kind, len(l), k.db, mute)
		}
	}
	session = filepath.Join(dir, name+".ptx")
	ns.Files = folder.files
	if err := ptx.WriteSession(session, ns); err != nil {
		return "", "", err
	}
	progress(1)

	var r strings.Builder
	total := 0
	for _, t := range ns.Tracks {
		total += len(t.Clips)
	}
	title := "PRO TOOLS SESSION: " + session + "\nFrom"
	if light {
		title = "FL STUDIO PROJECT: " + flpPath + "\nSaved by"
	}
	fmt.Fprintf(&r, "%s FL Studio %s, %s BPM, %d Hz, %d tracks, %d clips\n\n%s", title, p.Version, ptx.FormatBPM(p.BPM), sr, len(ns.Tracks), total, rows.String())
	note := func(f string, a ...any) { fmt.Fprintf(&r, "\n"+f+"\n", a...) }
	list := func(l []string) {
		for _, x := range head(l, 15) {
			fmt.Fprintf(&r, "  %s\n", x)
		}
	}
	if len(missing) > 0 {
		note("NOT FOUND, their clips are left out: %d sounds", len(missing))
		list(missing)
	}
	if len(unread) > 0 {
		note("SOUNDS WITH A PROBLEM:")
		list(unread)
	}
	if len(notes.rendered) > 0 {
		note("Notes played by FL Studio, without effects: %d channels", len(notes.rendered))
		list(notes.rendered)
	}
	if len(notes.samples) > 0 {
		note("Notes played by FLPTX from the samples: %d channels", len(notes.samples))
		list(notes.samples)
	}
	if len(notes.odd) > 0 {
		note("Close to FL Studio, not the same: these settings of the samples are not followed exactly")
		list(notes.odd)
	}
	if len(notes.needs) > 0 {
		note("WITHOUT SOUND: instruments only FL Studio can play. Their notes are in the editor and in the MIDI file. FLPTX can also have FL Studio play them: Convert menu.")
		list(notes.needs)
	}
	if len(stretched) > 0 {
		note("WARNING: these clips are moved with the pitch knob of their channel in FL Studio, and are NOT here:")
		list(stretched)
	}
	if p.Autos > 0 {
		note("Left out: %d automation clips.", p.Autos)
	}
	var fx []string
	seenFx := map[int]bool{0: true}
	for _, k := range append(append([]key(nil), keys...), key{}) {
		if in := p.Inserts[k.insert]; len(in.Effects) > 0 && (!seenFx[k.insert] || k == (key{})) {
			seenFx[k.insert] = true
			n := in.Name
			if k.insert == 0 {
				n = "Master"
			} else if n == "" {
				n = fmt.Sprintf("Insert %d", k.insert)
			}
			fx = append(fx, n+": "+strings.Join(effectNames(in.Effects), ", "))
		}
	}
	if len(fx) > 0 {
		note("EFFECTS, not copied. This is what each mixer track had in FL Studio:")
		sort.Strings(fx)
		for _, x := range fx {
			fmt.Fprintf(&r, "  %s\n", x)
		}
	}
	if crossed > 0 {
		note("%d crossfades between clips are in the sounds.", crossed)
	}
	if stereoPan > 0 {
		note("%d stereo tracks are panned in FL Studio: their pan is not copied.", stereoPan)
	}
	if overlaps > 0 {
		note("%d tracks added for clips that play over each other.", overlaps)
	}
	if baked > 0 {
		note("%d clips have a fade or a level of their own: it is in their file.", baked)
	}
	var kinds []string
	for k := range turned {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		note("%s files turned into WAV files: %d.", k, turned[k])
	}
	if len(starts) > 0 {
		note("Where these sounds start (encoders add a short silence):")
		list(starts)
	}

	for hz, n := range resampled {
		note("Sounds converted from %[2]d Hz to %[3]d Hz: %[1]d.", n, hz, sr)
	}
	if p.Markers > 0 {
		note("Left out: %d markers.", p.Markers)
	}
	if p.MoreArr > 0 {
		note("Only the current arrangement is here: %d others hold clips.", p.MoreArr)
	}
	if past > 0 {
		note("%d clips play nothing (they start after the end of their sound).", past)
	}
	if p.Sends > 0 {
		note("Sends between mixer tracks are not copied: %d.", p.Sends)
	}
	if light {
		if spare > 0 {
			note("%d sounds of the project are placed nowhere: see Unused takes.", spare)
		}
		text := r.String()
		if i := strings.Index(text, "\n\n"); i > 0 {
			side.Notes = append(side.Notes, text[i:])
		}
		for _, m := range missing {
			side.Absent = append(side.Absent, m+" (not found)")
		}
		side.Absent = append(side.Absent, lost...)
		side.Needs, side.Played, side.Silent = notes.needs, noted, silent
		if err := ptx.WriteSide(session, side); err != nil {
			return "", "", err
		}
	}
	return session, r.String(), nil
}

func sidePlugins(l []flp.Effect) (out []ptx.SidePlugin) {
	for _, e := range l {
		out = append(out, ptx.SidePlugin{Name: e.Name, Off: e.Off})
	}
	return out
}

func effectNames(l []flp.Effect) (out []string) {
	for _, e := range l {
		n := e.Name
		if e.Off {
			n += " (off)"
		}
		out = append(out, n)
	}
	return out
}

// crossfade puts two clips that cover each other with a fade out and a fade in on one track, which Pro Tools can only
// do with a fade of its own: what both play together is added up in the first one's file, and the second starts
// after it. Clips with fades each have a file of their own.
func crossfade(a, b *ptx.NewClip, x, y flp.Item, f *soundFolder) (bool, error) {
	files, dir := f.files, f.dir
	n := a.Start + a.Length - b.Start
	if n < 17 || n >= b.Length || n >= a.Length || x.FadeOut == 0 || y.FadeIn == 0 || a.Muted != b.Muted {
		return false, nil
	}
	pa := filepath.Join(dir, files[a.File].Name)
	sa, err := wav.Read(pa)
	if err != nil {
		return false, err
	}
	sb, err := wav.Read(filepath.Join(dir, files[b.File].Name))
	if err != nil {
		return false, err
	}
	ch := int64(sa.Channels)
	if int64(sb.Channels) != ch {
		return false, nil
	}
	for i := int64(0); i < n*ch; i++ {
		k := (a.Offset+a.Length-n)*ch + i
		sa.Data[k] = max(-1, min(1, sa.Data[k]+sb.Data[b.Offset*ch+i]))
	}
	if err := wav.Write24(pa, sa.Rate, sa.Channels, sa.Data); err != nil {
		return false, err
	}
	if !f.light {
		if files[a.File].ID, err = ptx.NumberWAV(pa, f.taken); err != nil {
			return false, err
		}
	}
	b.Start, b.Offset, b.Length = b.Start+n, b.Offset+n, b.Length-n
	return true, nil
}

// readSound reads a WAV or MP3 file. asIs is the file when it can be copied as it is. An MP3 starts with a little
// silence its encoder added: cut tells that it was removed. FL Studio's own clips say if it counts that silence:
// a clip that was never cut is as long as the sound.
func readSound(path string, p *flp.Project, items []int) (snd *wav.Sound, asIs, kind, how string, err error) {
	m, kind, err := sound.Read(path)
	if err != nil {
		return nil, "", kind, "", err
	}
	snd = &wav.Sound{Rate: m.Rate, Channels: m.Channels, Data: m.Data}
	if kind == "WAV" {
		h, err := wav.Open(path)
		if err != nil {
			return nil, "", kind, "", err
		}
		if bits, float, _ := h.Layout(); !float && (bits == 16 || bits == 24) {
			asIs = path
		}
		return snd, asIs, kind, "", nil
	}
	c, why := pickCut(m, p, items)
	if len(m.Cuts) > 1 {
		how = fmt.Sprintf("%s: %s, %s", filepath.Base(path), c.Why, why)
	}
	if c.Lead > 0 || c.First > 0 || c.Last < snd.Frames() {
		snd.Data = append(make([]float32, c.Lead*m.Channels), m.Data[c.First*m.Channels:c.Last*m.Channels]...)
	}
	return snd, "", kind, how, nil
}

// pickCut finds how FL Studio takes a compressed sound. Encoders add silence before it, and programs do not agree
// on removing it: a clip that goes to the end of the sound tells how long it is for FL Studio, to a tick.
func pickCut(m *mp3.Decoded, p *flp.Project, items []int) (mp3.Cut, string) {
	if len(m.Cuts) == 0 {
		return mp3.Cut{First: m.First, Last: m.Last}, ""
	}
	end := 0.0
	for _, i := range items {
		end = max(end, p.Items[i].Offset+p.Items[i].Length)
	}
	tick := 60 / p.BPM / float64(p.PPQ)
	best, off := -1, .75
	for i, c := range m.Cuts {
		if d := math.Abs(end-float64(c.Len())/float64(m.Rate)) / tick; d < off-.01 {
			best, off = i, d
		}
	}
	if best < 0 {
		return m.Cuts[0], "a guess: no clip shows its length in FL Studio"
	}
	return m.Cuts[best], "the length it has in FL Studio"
}

// applyStretch plays a sound at the length and the pitch its channel gives it.
func applyStretch(s *wav.Sound, t flp.Stretch) *wav.Sound {
	n := s.Frames()
	if n == 0 {
		return s
	}
	if s.Channels > 2 {
		s = firstTwo(s)
	}
	out := float64(n)
	if t.Seconds > 0 {
		out = t.Seconds * float64(s.Rate)
	}
	if t.Times > 0 {
		out *= t.Times
	}
	out = math.Max(1, math.Min(out, 1800*float64(s.Rate)))
	d := s.Data
	if t.Speed {
		d = stretch.Resample(d, s.Channels, float64(n)/out*math.Exp2(t.Cents/1200))
	} else {
		d = stretch.Process(d, s.Channels, t.Cents/100, int(math.Round(out)))
	}
	return &wav.Sound{Rate: s.Rate, Channels: s.Channels, Data: d}
}

func samples(sec float64) int64 { return int64(math.Round(sec * ptx.SessionRate)) }

func head(l []string, n int) []string {
	if len(l) > n {
		return append(append([]string(nil), l[:n]...), fmt.Sprintf("... and %d more", len(l)-n))
	}
	return l
}

func peak(d []float32) float32 {
	var m float32
	for _, v := range d {
		m = max(m, v, -v)
	}
	return m
}

func lower(d []float32, g float32) {
	for i := range d {
		d[i] *= g
	}
}

func firstTwo(s *wav.Sound) *wav.Sound {
	o := &wav.Sound{Rate: s.Rate, Channels: 2}
	for i := 0; i+s.Channels <= len(s.Data); i += s.Channels {
		o.Data = append(o.Data, s.Data[i], s.Data[i+1])
	}
	return o
}

// shape puts a clip's fades and level in its samples.
func shape(d []float32, ch int, it flp.Item) {
	n := len(d) / ch
	in, out := it.FadeIn*ptx.SessionRate, it.FadeOut*ptx.SessionRate
	for i := 0; i < n; i++ {
		g := it.Gain
		if float64(i) < in {
			g *= float64(i) / in
		}
		if r := float64(n - 1 - i); r < out {
			g *= r / out
		}
		for c := 0; c < ch; c++ {
			d[i*ch+c] = float32(math.Max(-1, math.Min(1, float64(d[i*ch+c])*g)))
		}
	}
}

func winBase(p string) string { return p[strings.LastIndexAny(p, `\/`)+1:] }

func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, s)
	if s = strings.TrimRight(strings.TrimSpace(s), ". "); s == "" {
		s = "Audio"
	}
	return s
}

// madeHere matches the folders FLPTX writes.
var madeHere = regexp.MustCompile(`(?i) - (Pro Tools|edited|stems)( \d+)?$`)

// finder tells where a sound of a project is: where the project says, next to the project, or in a folder.
func finder(project, more string) func(string) string {
	byName := map[string]string{}
	index := func(root string, deep int) {
		if root == "" {
			return
		}
		n := 0
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if n++; err != nil || n > 200000 {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if madeHere.MatchString(d.Name()) { // a session FLPTX wrote: its sounds are not those of the project
					return filepath.SkipDir
				}
				if rel, _ := filepath.Rel(root, p); rel != "." && strings.Count(rel, string(filepath.Separator)) >= deep {
					return filepath.SkipDir
				}
				return nil
			}
			if sound.Known(strings.ToLower(d.Name())) {
				for _, k := range ptx.NameKeys(d.Name()) {
					if byName[k] == "" {
						byName[k] = p
					}
				}
			}
			return nil
		})
	}
	index(more, 12)
	index(project, 3)
	return func(s string) string {
		for _, s := range flFolders(s) {
			if st, err := os.Stat(s); err == nil && !st.IsDir() {
				return s
			}
		}
		if st, err := os.Stat(s); err == nil && !st.IsDir() {
			return s
		}
		for _, k := range ptx.NameKeys(winBase(s)) {
			if p := byName[k]; p != "" {
				return p
			}
		}
		return ""
	}
}

// flFolders is the places a path that starts with one of FL Studio's own names can be.
func flFolders(s string) []string {
	const user, factory = "%FLStudioUserData%", "%FLStudioFactoryData%"
	var roots []string
	rest := ""
	switch {
	case strings.HasPrefix(s, user):
		rest = s[len(user):]
		if d := flUserData(); d != "" {
			roots = append(roots, d, filepath.Join(d, "FL Studio"))
		}
		if home, err := os.UserHomeDir(); err == nil {
			for _, d := range []string{"Documents", filepath.Join("OneDrive", "Documents")} {
				roots = append(roots, filepath.Join(home, d, "Image-Line", "FL Studio"))
			}
		}
	case strings.HasPrefix(s, factory):
		rest = s[len(factory):]
		for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if d := os.Getenv(v); d != "" {
				m, _ := filepath.Glob(filepath.Join(d, "Image-Line", "FL Studio*"))
				sort.Sort(sort.Reverse(sort.StringSlice(m)))
				roots = append(roots, m...)
			}
		}
	}
	var out []string
	for _, r := range roots {
		out = append(out, filepath.Join(r, filepath.FromSlash(strings.ReplaceAll(rest, `\`, "/"))))
	}
	return out
}

// MissingSounds counts the sounds of an FL Studio project that are not where it says, nor next to it.
func MissingSounds(flpPath string) (missing, all int, err error) {
	raw, err := os.ReadFile(flpPath)
	if err != nil {
		return 0, 0, err
	}
	p, err := flp.ReadProject(raw)
	if err != nil {
		return 0, 0, err
	}
	where := finder(filepath.Dir(flpPath), "")
	seen := map[string]bool{}
	look := func(s string) {
		if !seen[s] {
			seen[s] = true
			all++
			if where(s) == "" {
				missing++
			}
		}
	}
	for _, it := range p.Items {
		look(p.Channels[it.Channel].Sample)
	}
	for _, x := range parts(p) {
		if c := p.Channels[x.channel]; c.Kind == 0 && c.Sample != "" {
			look(c.Sample)
		}
	}
	return missing, all, nil
}
