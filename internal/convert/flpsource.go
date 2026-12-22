package convert

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/stems"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// OpenFLP makes an FL Studio project ready for everything FLPTX does with a session: it is written as one in a
// folder of cache, once for each state of the project. find is where to look for its sounds, "" for the usual places.
func OpenFLP(path, find, cache string, progress func(float64)) (Source, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Source{}, err
	}
	renders := RenderDir(cache, path)
	h := sha256.Sum256([]byte(fmt.Sprint("8|", rendered(renders), path, "|", st.Size(), "|", st.ModTime().UnixNano(), "|", find)))
	dir := filepath.Join(cache, fmt.Sprintf("flp-%x", h[:10]))
	session := filepath.Join(dir, safeName(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))+".ptx")
	s := ptx.ReadSide(session)
	if s == nil || !current(s) {
		if err := os.RemoveAll(dir); err != nil {
			return Source{}, err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return Source{}, err
		}
		if _, _, err := toPTX(path, find, renders, dir, true, progress); err != nil {
			os.RemoveAll(dir)
			return Source{}, err
		}
		if s = ptx.ReadSide(session); s == nil {
			return Source{}, errors.New("the project could not be prepared")
		}
		keepLast(cache, "flp-*", 6)
	}
	return Source{PTX: session, FLP: path, Lacks: lacks(s), Needs: len(s.Needs) > 0, Note: fmt.Sprintf("FL STUDIO PROJECT: %s\nSaved by FL Studio %s%s", path, s.Version, strings.Join(s.Notes, "\n"))}, nil
}

// lacks says in a few words what of the project is not in the editor; "" when all is there.
func lacks(s *ptx.Side) string {
	var l []string
	if n := len(s.Absent); n > 0 {
		word := "sounds are"
		if n == 1 {
			word = "sound is"
		}
		l = append(l, fmt.Sprintf("%d %s not here: %s.", n, word, strings.Join(head(s.Absent, 4), "; ")))
	}
	if n := len(s.Needs); n > 0 {
		word := "instruments show their notes but have"
		if n == 1 {
			word = "instrument shows its notes but has"
		}
		l = append(l, fmt.Sprintf("%d %s no sound here, only FL Studio has it: %s.", n, word, strings.Join(head(s.Needs, 6), ", ")))
	}
	return strings.Join(l, " ")
}

// current tells whether the sounds of the project are still those it was prepared with.
func current(s *ptx.Side) bool {
	if len(s.Absent) > 0 { // they may be there now
		return false
	}
	for p, t := range s.Sources {
		if st, err := os.Stat(p); err == nil && !st.ModTime().Equal(t) {
			return false
		}
	}
	return true
}

// keepLast removes the oldest projects of the cache. The sounds in it are copies, or second names of the files.
func keepLast(cache, kind string, n int) {
	l, _ := filepath.Glob(filepath.Join(cache, kind))
	age := func(p string) int64 {
		if st, err := os.Stat(p); err == nil {
			return st.ModTime().UnixNano()
		}
		return 0
	}
	sort.Slice(l, func(a, b int) bool { return age(l[a]) > age(l[b]) })
	for i := n; i < len(l); i++ {
		os.RemoveAll(l[i])
	}
}

var clipNumber = regexp.MustCompile(`-\d+$`)

// SaveSession writes a session as a new Pro Tools session, after edit has changed it: outDir/<name>/<name>.ptx and
// the sounds it uses. Clip levels and fades are put in copies of the sounds. It is for sessions FLPTX wrote
// itself: a stereo track plays files with two channels.
func SaveSession(session, audioDir, outDir, name string, edit func(*ptx.PTXAudio), progress func(float64)) (out, report string, err error) {
	if progress == nil {
		progress = func(float64) {}
	}
	side := ptx.ReadSide(session)
	au, err := ptx.ReadPTXAudio(session)
	if err != nil {
		return "", "", err
	}
	tempo, err := ptx.ExtractTempo(session)
	if err != nil || len(tempo.Events) == 0 {
		return "", "", errors.New("the session has no tempo")
	}
	if edit != nil {
		edit(au)
	}
	dir := filepath.Join(outDir, name)
	for n := 2; ; n++ {
		if _, e := os.Stat(dir); e != nil {
			break
		}
		dir = filepath.Join(outDir, fmt.Sprintf("%s %d", name, n))
	}
	f := newSoundFolder(filepath.Join(dir, "Audio Files"), false)
	if err = os.MkdirAll(f.dir, 0o755); err != nil {
		return "", "", err
	}
	ns := ptx.NewSession{Name: name, BPM: tempo.Events[0].BPM}
	if ns.Folder, err = filepath.Abs(dir); err != nil {
		return "", "", err
	}
	var last string
	var lastSound *wav.Sound
	read := func(file string) (*wav.Sound, error) {
		if file != last || lastSound == nil {
			s, err := wav.Read(filepath.Join(audioDir, file))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
			last, lastSound = file, s
		}
		return lastSound, nil
	}
	whole := map[string]int{}
	levels := map[string]ptx.Output{} // of each track, with those of what it goes through
	if au.Mixer != nil {
		for _, t := range au.Mixer.Tracks {
			if _, ok := levels[t.Name]; ok || len(t.Outputs) == 0 {
				continue
			}
			o := t.Outputs[0]
			for to, n := o.Target, 0; to >= 0 && to < len(au.Mixer.Tracks) && n < 9; n++ {
				b := au.Mixer.Tracks[to].Outputs
				if len(b) == 0 {
					break
				}
				o.DB, o.Muted, to = o.DB+b[0].DB, o.Muted || b[0].Muted, b[0].Target
			}
			levels[t.Name] = o
		}
	}
	names, channels := map[string]int{}, map[string]int{}
	var rows strings.Builder
	total, baked := 0, 0
	for i := 0; i < len(au.Lines); i++ {
		progress(float64(i) / float64(len(au.Lines)))
		l := au.Lines[i]
		if l.Inactive {
			continue
		}
		sides := [][]ptx.AudioClip{l.Clips}
		if i+1 < len(au.Lines) && au.Lines[i+1].Name == l.Name && au.Lines[i+1].Channel == 1 && l.Channel == 0 {
			i++
			sides = append(sides, au.Lines[i].Clips)
		}
		// a stereo sound that was put on a mono track makes it a stereo one: its mono clips keep their place
		wide := false
		if len(sides) == 1 {
			for _, c := range l.Clips {
				if _, ok := channels[c.File]; !ok {
					if w, err := wav.Open(filepath.Join(audioDir, c.File)); err == nil {
						channels[c.File] = w.Channels
					}
				}
				wide = wide || channels[c.File] == 2
			}
			if wide {
				sides = append(sides, l.Clips)
			}
		}
		place := [2]float64{1, 1}
		t := ptx.NewTrack{Name: l.Name, Stereo: len(sides) == 2}
		for n := 2; names[strings.ToLower(t.Name)] > 0; n++ {
			t.Name = fmt.Sprintf("%s.%d", l.Name, n)
		}
		names[strings.ToLower(t.Name)]++
		if o, ok := levels[l.Name]; ok {
			t.DB, t.Pan, t.Muted = math.Max(-144, math.Min(12, o.DB)), o.Pan, o.Muted
		}
		if wide {
			place[0], place[1] = stems.PanGains(t.Pan * 100)
			t.Pan = 0
		}
		// the same clip on both sides is one clip
		type pair struct {
			c    ptx.AudioClip
			side [2]*ptx.AudioClip
		}
		var clips []pair
		for q, cs := range sides {
		next:
			for k := range cs {
				c := &cs[k]
				if q == 1 {
					for j := range clips {
						if x := &clips[j]; x.side[1] == nil && x.c.Start == c.Start && x.c.Length == c.Length && x.c.File == c.File && x.c.SrcOffset == c.SrcOffset {
							x.side[1] = c
							continue next
						}
					}
				}
				p := pair{c: *c}
				p.side[q] = c
				clips = append(clips, p)
			}
		}
		sort.SliceStable(clips, func(a, b int) bool { return clips[a].c.Start < clips[b].c.Start })
		for _, p := range clips {
			c := p.c
			if side != nil && side.Silent[c.File] {
				continue
			}
			s, err := read(c.File)
			if err != nil {
				return "", "", err
			}
			if s.Rate != ptx.SessionRate || c.SrcOffset < 0 || c.SrcOffset >= int64(s.Frames()) || c.Length < 1 {
				continue
			}
			c.Length = min(c.Length, int64(s.Frames())-c.SrcOffset)
			n := ptx.NewClip{Start: c.Start, Offset: c.SrcOffset, Length: c.Length, Muted: c.Muted}
			if side != nil && side.Played[c.File] != nil { // the pattern, without the number of the clip
				n.Name = clipNumber.ReplaceAllString(strings.TrimSuffix(c.RegionName, ".L"), "")
			}
			plain := c.FadeIn == 0 && c.FadeOut == 0 && c.Gain == nil && s.Channels == len(sides) && (len(sides) == 1 || p.side[0] != nil && p.side[1] != nil)
			if plain {
				w, ok := whole[c.File]
				if !ok {
					src := filepath.Join(audioDir, c.File)
					if w, err = f.add(strings.TrimSuffix(c.File, filepath.Ext(c.File)), s, src); err != nil {
						return "", "", err
					}
					whole[c.File] = w
				}
				n.File = w
			} else {
				d := make([]float32, c.Length*int64(len(sides)))
				for q := range sides {
					x := p.side[q]
					if len(sides) == 1 {
						x = p.side[0]
					}
					if x == nil {
						continue
					}
					for k := int64(0); k < c.Length; k++ {
						at := (c.SrcOffset + k) * int64(s.Channels)
						v := float64(s.Data[at+int64(min(q, s.Channels-1))])
						if len(sides) == 1 && s.Channels == 2 {
							v = (v + float64(s.Data[at+1])) / 2
						}
						if wide && s.Channels == 1 {
							v *= place[q]
						}
						if x.Gain != nil {
							v *= math.Pow(10, x.Gain.At(c.SrcOffset+k)/20)
						}
						d[k*int64(len(sides))+int64(q)] = float32(math.Max(-1, math.Min(1, v*stems.FadeGain(*x, k))))
					}
				}
				if n.File, err = f.add(strings.TrimSuffix(c.File, filepath.Ext(c.File))+" - clip", &wav.Sound{Rate: s.Rate, Channels: len(sides), Data: d}, ""); err != nil {
					return "", "", err
				}
				n.Offset = 0
				baked++
			}
			if k := len(t.Clips) - 1; k >= 0 && t.Clips[k].Start+t.Clips[k].Length > n.Start { // the later one is on top
				if t.Clips[k].Length = n.Start - t.Clips[k].Start; t.Clips[k].Length < 1 {
					t.Clips = t.Clips[:k]
				}
			}
			t.Clips = append(t.Clips, n)
		}
		if len(t.Clips) == 0 {
			continue
		}
		total += len(t.Clips)
		ns.Tracks = append(ns.Tracks, t)
		kind, mute := "mono", ""
		if t.Stereo {
			kind = "stereo"
		}
		if t.Muted {
			mute = ", muted"
		}
		fmt.Fprintf(&rows, "  track %d: %s (%s, clips: %d, %+.1f dB%s)\n", len(ns.Tracks), t.Name, kind, len(t.Clips), t.DB, mute)
	}
	ns.Files = f.files
	out = filepath.Join(dir, name+".ptx")
	if err = ptx.WriteSession(out, ns); err != nil {
		return "", "", err
	}
	progress(1)
	report = fmt.Sprintf("PRO TOOLS SESSION, with your edits: %s\n%s BPM, %d Hz, %d tracks, %d clips\n\n%s", out, ptx.FormatBPM(ns.BPM), ptx.SessionRate, len(ns.Tracks), total, rows.String())
	if baked > 0 {
		report += fmt.Sprintf("\n%d clips have a fade or a level of their own: it is in their file.\n", baked)
	}
	if side != nil {
		report += "\nThe effects of FL Studio are not copied.\n"
	}
	return out, report, nil
}
