// Package stems writes one WAV per Pro Tools track, every file starting at the session start and
// of the same length, with the edits, clip gain and fades applied: what a mixing engineer or any
// other DAW needs, without Pro Tools.
package stems

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/stretch"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// Result of an export.
type Result struct {
	Dir   string
	Files []string
	Text  string
}

type stem struct {
	of    string // for old takes: the track they were on
	name  string
	lines []ptx.AudioLine // one, or a left and a right line
}

// tracks groups the playing lines into tracks: two lines of one name are its left and right.
func tracks(au *ptx.PTXAudio) []stem {
	var out []stem
	for i := 0; i < len(au.Lines); i++ {
		l := au.Lines[i]
		if l.Inactive || len(l.Clips) == 0 && !au.KeepEmpty {
			continue
		}
		s := stem{name: l.Name, lines: []ptx.AudioLine{l}}
		if i+1 < len(au.Lines) && au.Lines[i+1].Name == l.Name && !au.Lines[i+1].Inactive {
			s.lines = append(s.lines, au.Lines[i+1])
			i++
		}
		out = append(out, s)
	}
	return out
}

// fileName keeps letters of any language, digits, spaces and . _ -
func fileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == ' ' || r == '.' || r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127:
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	n := strings.Join(strings.Fields(b.String()), " ")
	n = strings.Trim(n, ". ")
	if n == "" {
		n = "Track"
	}
	return n
}

// fadeGain is the clip's fade level at sample i of the clip (equal power, like Pro Tools' default).
func fadeGain(c ptx.AudioClip, i int64) float64 {
	g := 1.0
	if c.FadeIn > 0 && i < c.FadeIn {
		g *= math.Sin(math.Pi / 2 * float64(i) / float64(c.FadeIn))
	}
	if c.FadeOut > 0 && i >= c.Length-c.FadeOut {
		g *= math.Sin(math.Pi / 2 * float64(c.Length-i) / float64(c.FadeOut))
	}
	return g
}

// Export writes the stems of a session into a new folder in outDir. edit, when given, changes
// the session first (the player's edits).
func Export(ptxPath, audioDir, outDir string, edit func(*ptx.PTXAudio), progress func(float64)) (Result, error) {
	if progress == nil {
		progress = func(float64) {}
	}
	au, err := ptx.ReadPTXAudio(ptxPath)
	if err != nil {
		return Result{}, err
	}
	if edit != nil {
		edit(au)
	}
	au.KeepEmpty = false
	if audioDir == "" {
		return Result{}, fmt.Errorf("no Audio Files folder found")
	}
	if side := ptx.ReadSide(ptxPath); side != nil { // tracks that only show notes
		var keep []ptx.AudioLine
		for _, l := range au.Lines {
			if len(l.Clips) == 0 || !side.Silent[l.Clips[0].File] {
				keep = append(keep, l)
			}
		}
		au.Lines = keep
	}
	ts := tracks(au)
	if len(ts) == 0 {
		return Result{}, fmt.Errorf("no clips to export")
	}
	var end int64
	for _, t := range ts {
		for _, l := range t.lines {
			for _, c := range l.Clips {
				if !c.Muted {
					end = max(end, c.Start+c.Length)
				}
			}
		}
	}
	stemName := strings.TrimSuffix(filepath.Base(ptxPath), filepath.Ext(ptxPath))
	dir := filepath.Join(outDir, fileName(stemName)+" - stems")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Result{}, err
	}
	sr := au.SampleRate
	res := Result{Dir: dir}
	var report strings.Builder
	var missing, rate []string
	cache := map[string]*wav.Sound{}
	var cacheOrder []string
	load := func(p string) *wav.Sound {
		if s, ok := cache[p]; ok {
			return s
		}
		s, err := wav.Read(p)
		if err != nil {
			s = nil
		}
		cache[p] = s
		cacheOrder = append(cacheOrder, p)
		if len(cacheOrder) > 6 { // a few files at a time: whole songs can be large
			delete(cache, cacheOrder[0])
			cacheOrder = cacheOrder[1:]
		}
		return s
	}
	used := map[string]int{}
	for ti, t := range ts {
		progress(float64(ti) / float64(len(ts)))
		buf, ch, peak, placed := renderStem(t, audioDir, end, sr, load, &missing, &rate)
		if placed == 0 {
			continue
		}
		name := fileName(t.name)
		used[name]++
		if used[name] > 1 {
			name = fmt.Sprintf("%s %d", name, used[name])
		}
		out := filepath.Join(dir, fmt.Sprintf("%02d %s.wav", len(res.Files)+1, name))
		write := wav.Write24
		kind := "24-bit"
		if peak > 1 { // louder than full scale: keep it in a float file rather than clip it
			write, kind = wav.WriteFloat, "32-bit float (peaks above 0 dBFS)"
		}
		if err := write(out, sr, ch, buf); err != nil {
			return res, err
		}
		res.Files = append(res.Files, out)
		side := "mono"
		if ch == 2 {
			side = "stereo"
		}
		fmt.Fprintf(&report, "  %s  (%s, %s)\n", filepath.Base(out), side, kind)
	}
	progress(1)
	if len(res.Files) == 0 {
		return res, fmt.Errorf("none of the audio files were found in %s", audioDir)
	}
	info := writeInfo(dir, ptxPath, au, end)
	var sb strings.Builder
	fmt.Fprintf(&sb, "STEMS: %d files in\n%s\n\n", len(res.Files), dir)
	fmt.Fprintf(&sb, "Every file starts at the session start (0:00) and lasts %s, at %d Hz: drop them all at the\nstart of a project and they line up. Edits, clip gain and fades are applied; no plug-ins and\nno fader levels.\n\n%s\n", ptx.FormatClock(float64(end)/float64(sr)), sr, info)
	sb.WriteString(report.String())
	if len(missing) > 0 {
		sb.WriteString(fmt.Sprintf("\n%d clips left out, their audio file is missing:\n", len(missing)))
		for i, m := range uniq(missing) {
			if i == 15 {
				sb.WriteString("  ...\n")
				break
			}
			sb.WriteString("  " + m + "\n")
		}
	}
	if len(rate) > 0 {
		sb.WriteString(fmt.Sprintf("\nWARNING: %d files are not at the session's %d Hz and may play at the wrong speed:\n  %s\n", len(uniq(rate)), sr, strings.Join(uniq(rate), "\n  ")))
	}
	res.Text = sb.String()
	return res, nil
}

func uniq(a []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range a {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// writeInfo saves the tempo and markers next to the stems, since WAV files do not carry them.
func writeInfo(dir, ptxPath string, au *ptx.PTXAudio, end int64) string {
	var sb strings.Builder
	sb.WriteString("Session: " + filepath.Base(ptxPath) + "\n")
	if res, err := ptx.ExtractTempo(ptxPath); err == nil && len(res.Events) > 0 {
		ev := res.Events
		if g, ok := au.LeftoverTempo(ev); ok {
			ev = []ptx.TempoEvent{{BPM: g}}
		}
		sb.WriteString("Tempo: " + ptx.FormatBPM(ev[0].BPM) + " BPM")
		if len(ev) > 1 {
			sb.WriteString(" at the start (the tempo changes; see the session)")
		}
		sb.WriteString("\n")
	}
	fmt.Fprintf(&sb, "Sample rate: %d Hz\nLength: %s\n", au.SampleRate, ptx.FormatClock(float64(end)/float64(au.SampleRate)))
	if len(au.Markers) > 0 {
		sb.WriteString("Markers (bar):\n")
		for _, m := range au.Markers {
			fmt.Fprintf(&sb, "  %-12s bar %.0f\n", m.Name, float64(m.Ticks)/ptx.TicksPerBeat/4+1)
		}
	}
	os.WriteFile(filepath.Join(dir, "Session info.txt"), []byte(strings.ReplaceAll(sb.String(), "\n", "\r\n")), 0o644)
	return sb.String()
}

// stretchedClip is a clip Elastic Audio stretches, with its clip gain, at its timeline length.
func stretchedClip(path string, s *wav.Sound, c ptx.AudioClip, load func(string) *wav.Sound) []float32 {
	a := int(max(0, c.SrcOffset))
	b := min(int(c.SrcOffset+c.SrcSpan()), s.Frames())
	if b <= a {
		return make([]float32, int(c.Length)*s.Channels)
	}
	if pp, side := stretch.Partner(path); pp != "" && s.Channels == 1 {
		if ps := load(pp); ps != nil && ps.Channels == 1 && ps.Rate == s.Rate {
			return stretch.Pair(s.Data, ps.Data, side, a, b, int(c.Length), c.Pitch, func(i int) float32 {
				if c.Gain == nil {
					return 1
				}
				return float32(math.Pow(10, c.Gain.At(int64(i))/20))
			})
		}
	}
	in := make([]float32, (b-a)*s.Channels)
	for i := a; i < b; i++ {
		g := float32(1)
		if c.Gain != nil {
			g = float32(math.Pow(10, c.Gain.At(int64(i))/20))
		}
		for k := 0; k < s.Channels; k++ {
			in[(i-a)*s.Channels+k] = s.Data[i*s.Channels+k] * g
		}
	}
	return stretch.Process(in, s.Channels, c.Pitch, int(c.Length))
}

// renderStem plays a track's clips into a buffer as long as the session: mono, or stereo for
// two lines or stereo files. Clip gain, fades, Elastic Audio are applied.
func renderStem(t stem, audioDir string, end int64, sr int, load func(string) *wav.Sound, missing, rate *[]string) (buf []float32, ch int, peak float64, placed int) {
	// a stereo stem for two lines, or for one line that plays stereo files
	ch = len(t.lines)
	if ch == 1 {
		for _, c := range t.lines[0].Clips {
			if p := ptx.FindAudioFile(audioDir, c.File); p != "" {
				if s := load(p); s != nil && s.Channels >= 2 {
					ch = 2
					break
				}
			}
		}
	}
	buf = make([]float32, int(end)*ch)
	for li, l := range t.lines {
		for _, c := range l.Clips {
			if c.Muted || c.Length <= 0 {
				continue
			}
			p := ptx.FindAudioFile(audioDir, c.File)
			if p == "" {
				*missing = append(*missing, filepath.Base(strings.ReplaceAll(c.File, "\\", "/")))
				continue
			}
			s := load(p)
			if s == nil {
				*missing = append(*missing, filepath.Base(p)+" (unreadable)")
				continue
			}
			if s.Rate != sr {
				*rate = append(*rate, filepath.Base(p))
			}
			placed++
			data, nch, base := s.Data, s.Channels, c.SrcOffset
			frames := int64(s.Frames())
			if c.Stretch > 0 || c.Pitch != 0 { // Elastic Audio: the clip, stretched or pitched
				data, nch, base, frames = stretchedClip(p, s, c, load), 1, 0, c.Length
				if s.Channels > 1 {
					nch = s.Channels
				}
			}
			for i := int64(0); i < c.Length; i++ {
				at, src := c.Start+i, base+i
				if at < 0 || at >= end || src < 0 || src >= frames {
					continue
				}
				g := fadeGain(c, i)
				if c.Gain != nil && c.Stretch <= 0 && c.Pitch == 0 {
					g *= math.Pow(10, c.Gain.At(src)/20)
				}
				for k := 0; k < ch; k++ {
					var v float32
					switch {
					case len(t.lines) == 2: // line li fills its own side, from the matching channel of the file
						if k != li {
							continue
						}
						v = data[int(src)*nch+min(li, nch-1)]
					default:
						v = data[int(src)*nch+min(k, nch-1)]
					}
					x := float64(buf[int(at)*ch+k]) + float64(v)*g
					buf[int(at)*ch+k] = float32(x)
					peak = math.Max(peak, math.Abs(x))
				}
			}
		}
	}
	return buf, ch, peak, placed
}

// FadeGain is the level a clip's fades give its ith sample.
func FadeGain(c ptx.AudioClip, i int64) float64 { return fadeGain(c, i) }

// PanGains are the levels of a mono sound on the left and the right, for a pan from -100 to 100.
func PanGains(pan float64) (l, r float64) { return panGains(pan) }
