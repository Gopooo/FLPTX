// Package report turns a session's contents into the text shown on the Info tab.
package report

import (
	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"

	"fmt"
	"math"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

func clock(s float64) string {
	if s < 0 {
		s = 0
	}
	return fmt.Sprintf("%d:%04.1f", int(s)/60, math.Mod(s, 60))
}

func fit(s string, n int) string {
	if c := utf8.RuneCountInString(s); c > n {
		r := []rune(s)
		return string(r[:n-9]) + "…" + string(r[len(r)-8:])
	} else {
		return s + strings.Repeat(" ", n-c)
	}
}

func date(f ptx.FileInfo) string {
	if f.Created.IsZero() {
		return "-"
	}
	return f.Created.Format("2006-01-02 15:04")
}

func count(in *ptx.Info, u ptx.Usage) (n int, sec float64) {
	for _, f := range in.Files {
		if f.Usage == u {
			n++
			sec += f.Seconds
		}
	}
	return
}

func row(sb *strings.Builder, k, v string) {
	if v != "" {
		fmt.Fprintf(sb, "  %-16s %s\n", k, v)
	}
}

// Overview is the first page.
func Overview(in *ptx.Info) string {
	var sb strings.Builder
	sb.WriteString("SESSION\n")
	row(&sb, "File", filepath.Base(in.Path))
	row(&sb, "Saved with", strings.TrimSpace(in.App+" "+in.Version))
	row(&sb, "System", in.System)
	if in.Bits > 0 {
		b := fmt.Sprintf("%d-bit", in.Bits)
		if in.Bits == 32 {
			b += " float"
		}
		row(&sb, "Audio format", fmt.Sprintf("%g kHz, %s", float64(in.Rate)/1000, b))
	} else {
		row(&sb, "Audio format", fmt.Sprintf("%g kHz", float64(in.Rate)/1000))
	}
	row(&sb, "Length", clock(in.Length))

	sb.WriteString("\nTEMPO\n")
	if len(in.Tempo) > 0 {
		t := ptx.FormatBPM(in.Tempo[0].BPM) + " BPM"
		if len(in.Tempo) > 1 {
			t += fmt.Sprintf(" at the start, %d tempo events", len(in.Tempo))
		}
		row(&sb, "Session tempo", t)
		if n := len(in.IgnoredTempo); n > 0 {
			row(&sb, "Ignored", fmt.Sprintf("a change to %s BPM stored in the session: the clips do not follow it", ptx.FormatBPM(in.IgnoredTempo[n-1].BPM)))
		}
		if len(in.Tempo) == 1 {
			if g, ok := in.Audio.GuessTempo(in.Tempo[0].BPM); ok {
				row(&sb, "Real tempo", ptx.FormatBPM(g)+" BPM (the clips follow this one, not the session tempo)")
			}
		}
	}

	if len(in.Markers) > 0 {
		sb.WriteString("\nMARKERS\n")
		for _, m := range in.Markers {
			fmt.Fprintf(&sb, "  %-8s bar %-6.4g %s\n", clock(m.Seconds), m.Bar, m.Name)
		}
	}

	active, old, muted := map[string]bool{}, map[string]bool{}, 0
	clips := 0
	for _, l := range in.Audio.Lines {
		if l.Inactive {
			old[l.Name] = true
		} else {
			active[l.Name] = true
			if l.Channel == 0 {
				clips += len(l.Clips)
			}
		}
	}
	on, off := 0, 0
	if in.Audio.Mixer != nil {
		for _, t := range in.Audio.Mixer.Tracks {
			if len(t.Outputs) > 0 && t.Outputs[0].Muted {
				muted++
			}
			for _, p := range t.Plugins {
				if p.Active {
					on++
				} else {
					off++
				}
			}
		}
	}
	sb.WriteString("\nCONTENTS\n")
	if in.Audio.Mixer != nil {
		row(&sb, "Mixer tracks", fmt.Sprintf("%d (%d muted)", len(in.Audio.Mixer.Tracks), muted))
	}
	row(&sb, "Audio tracks", fmt.Sprintf("%d with clips, %d clips", len(active), clips))
	row(&sb, "Old playlists", fmt.Sprintf("%d", len(old)))
	row(&sb, "Plug-ins", fmt.Sprintf("%d active, %d inactive", on, off))
	gained, moving := 0, 0
	for _, l := range in.Audio.Lines {
		for _, c := range l.Clips {
			if !l.Inactive && c.Gain != nil {
				gained++
				if !c.Gain.Flat(c.Gain[0].DB) {
					moving++
				}
			}
		}
	}
	row(&sb, "Clip gain", fmt.Sprintf("%d clips (%d with drawn rides)", gained, moving))
	var auto []string
	if in.Audio.Mixer != nil {
		for _, t := range in.Audio.Mixer.Tracks {
			if t.Volume != nil {
				auto = append(auto, t.Name)
			}
		}
	}
	if len(auto) == 0 {
		row(&sb, "Fader automation", "none")
	} else {
		row(&sb, "Fader automation", strings.Join(auto, ", "))
	}
	var sendAuto, panAuto []string
	if in.Audio.Mixer != nil {
		for _, t := range in.Audio.Mixer.Tracks {
			for k, o := range t.Outputs {
				if k > 0 && o.Target >= 0 && (o.MuteAuto != nil || o.LevelAuto != nil) {
					v := t.Name + " > " + in.Audio.Mixer.Tracks[o.Target].Name
					if n := throws(o); n > 0 {
						v += fmt.Sprintf(" (opens %d times)", n)
					}
					sendAuto = append(sendAuto, v)
				}
				if k == 0 && o.PanAuto != nil {
					panAuto = append(panAuto, t.Name)
				}
			}
		}
	}
	if len(sendAuto) > 0 {
		row(&sb, "Send automation", strings.Join(sendAuto, ", "))
	}
	if len(panAuto) > 0 {
		row(&sb, "Pan automation", strings.Join(panAuto, ", "))
	}
	pitched := map[string]float64{}
	for _, l := range in.Audio.Lines {
		for _, c := range l.Clips {
			if c.Pitch != 0 && !l.Inactive {
				pitched[strings.TrimSuffix(c.RegionName, filepath.Ext(c.RegionName))] = c.Pitch
			}
		}
	}
	for n, p := range pitched {
		row(&sb, "Pitch shift", fmt.Sprintf("%s: %+g semitones (Elastic Audio)", n, p))
	}
	for _, f := range in.Audio.Stretched {
		v := fmt.Sprintf("%s stretched to %.1f %%", strings.TrimSuffix(filepath.Base(f.File), filepath.Ext(f.File)), f.Ratio*100)
		if f.FileBPM > 0 && len(in.Tempo) == 1 {
			v += fmt.Sprintf(" (%s BPM file played at %s BPM)", ptx.FormatBPM(f.FileBPM), ptx.FormatBPM(in.Tempo[0].BPM))
		}
		row(&sb, "Elastic Audio", v)
	}
	a, as := count(in, ptx.InUse)
	b, bs := count(in, ptx.OldTake)
	c, cs := count(in, ptx.Unused)
	row(&sb, "Audio files", fmt.Sprintf("%d", len(in.Files)))
	row(&sb, "  used", fmt.Sprintf("%-4d %s", a, clock(as)))
	row(&sb, "  old takes", fmt.Sprintf("%-4d %s", b, clock(bs)))
	row(&sb, "  unused", fmt.Sprintf("%-4d %s", c, clock(cs)))
	if in.AudioDir != "" {
		miss := 0
		for _, f := range in.Files {
			if f.Missing {
				miss++
			}
		}
		row(&sb, "  missing", fmt.Sprintf("%-4d not in %s", miss, filepath.Base(in.AudioDir)))
		row(&sb, "  unknown", fmt.Sprintf("%-4d in the folder but not in the session", len(in.Unknown)))
	}

	var first, last ptx.FileInfo
	for _, f := range in.Files {
		if f.Created.IsZero() {
			continue
		}
		if first.Created.IsZero() || f.Created.Before(first.Created) {
			first = f
		}
		if f.Created.After(last.Created) {
			last = f
		}
	}
	sb.WriteString("\nDATES (most likely UTC)\n")
	if !first.Created.IsZero() {
		row(&sb, "First audio", date(first)+"  "+first.Name)
		row(&sb, "Last audio", date(last)+"  "+last.Name)
	}
	if n := len(in.Dates); n > 0 {
		row(&sb, "Latest activity", in.Dates[n-1].Format("2006-01-02 15:04"))
		row(&sb, "Oldest trace", in.Dates[0].Format("2006-01-02")+"  (often the template the session was started from)")
	}
	if len(in.Paths) > 0 {
		sb.WriteString("\nLOCATIONS\n")
		for i, p := range in.Paths {
			k := "Saved as"
			if i > 0 {
				k = "Before that"
			}
			row(&sb, k, p)
		}
		seen := map[string]bool{path.Base(in.Paths[0]): true}
		for _, p := range in.Paths[1:] {
			if n := path.Base(p); !seen[n] {
				seen[n] = true
				row(&sb, "Old name", strings.TrimSuffix(n, path.Ext(n)))
			}
		}
	}
	if b := in.Bounce; b.Folder != "" {
		sb.WriteString("\nLAST BOUNCE\n")
		if b.Name == "" {
			b.Name = "(no name kept)"
		}
		row(&sb, "Name", b.Name)
		row(&sb, "Folder", b.Folder)
	}
	if in.Side != nil {
		for _, n := range in.Side.Notes {
			sb.WriteString("\nFROM THE PROJECT\n" + strings.TrimSpace(n) + "\n")
		}
	}
	return sb.String()
}

func level(db float64) string {
	if db <= -100 {
		return "-inf dB"
	}
	return fmt.Sprintf("%+.1f dB", db)
}

// Mixer lists every track with its plug-ins, output and sends.
func Mixer(in *ptx.Info) string {
	m := in.Audio.Mixer
	if m == nil || len(m.Tracks) == 0 {
		return "The mixer could not be read in this session.\n"
	}
	var sb strings.Builder
	clips := map[string]int{}
	for _, l := range in.Audio.Lines {
		if !l.Inactive && l.Channel == 0 {
			clips[l.Name] += len(l.Clips)
		}
	}
	if m.Centred > 0 {
		fmt.Fprintf(&sb, "NOTE: all %d mono tracks are stored hard left. They are treated as centred.\n\n", m.Centred)
	}
	target := func(o ptx.Output) string {
		if o.Target >= 0 {
			if n := m.Tracks[o.Target].Name; n != o.Bus && o.Bus != "" {
				return n + " (bus " + o.Bus + ")"
			} else {
				return n
			}
		}
		return o.Bus
	}
	for _, t := range m.Tracks {
		sb.WriteString(t.Name)
		if n := clips[t.Name]; n > 0 {
			fmt.Fprintf(&sb, "   [%d clips]", n)
		}
		if len(t.Outputs) > 0 && t.Outputs[0].Muted {
			sb.WriteString("   [MUTED]")
		}
		sb.WriteString("\n")
		for i, o := range t.Outputs {
			k := "Send"
			if i == 0 {
				k = "Out"
			}
			fmt.Fprintf(&sb, "    %-5s %-9s -> %s", k, level(o.DB), target(o))
			if i == 0 && math.Abs(o.Pan) > 0.005 {
				fmt.Fprintf(&sb, "   pan %+.0f", o.Pan*100)
			}
			if i > 0 && o.Muted {
				sb.WriteString("   (off)")
			}
			sb.WriteString("\n")
		}
		for i, p := range t.Plugins {
			st := ""
			if !p.Active {
				st = "   (inactive)"
			}
			fmt.Fprintf(&sb, "    %2d.   %s%s\n", i+1, pluginName(in, p), st)
			if len(p.Bands) == 0 {
				for _, s := range p.Settings {
					fmt.Fprintf(&sb, "            %-16s %s\n", s.Name, s.Value)
				}
			}
			for _, b := range p.Bands {
				shape := []string{"bell", "low shelf", "low cut", "high shelf", "high cut", "notch", "band pass", "tilt"}
				s := "band"
				if b.Shape >= 0 && b.Shape < len(shape) {
					s = shape[b.Shape]
				}
				if b.Shape == 2 || b.Shape == 4 {
					fmt.Fprintf(&sb, "            %-10s %6.0f Hz\n", s, b.Freq)
				} else {
					fmt.Fprintf(&sb, "            %-10s %6.0f Hz  %+5.1f dB  Q %.2f\n", s, b.Freq, b.Gain, b.Q)
				}
			}
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

func pluginName(in *ptx.Info, p ptx.Plugin) string {
	if n := in.PluginNames[p.Code]; n != "" {
		return n
	}
	for k, n := range in.PluginNames { // same plug-in in another channel format
		if len(p.Code) >= 8 && len(k) >= 8 && k[:8] == p.Code[:8] {
			return n
		}
	}
	return flp.PluginTitle(p)
}

func where(f ptx.FileInfo) string {
	if len(f.Places) == 0 {
		return "-"
	}
	p := f.Places[0]
	s := clock(p.Start)
	if p.Playlist != "" {
		s += "  " + p.Playlist
	}
	if n := len(f.Places); n > 1 {
		s += fmt.Sprintf("  (+%d)", n-1)
	}
	return s
}

// Files lists every audio file with its status.
func Files(in *ptx.Info) string {
	var sb strings.Builder
	a, _ := count(in, ptx.InUse)
	b, _ := count(in, ptx.OldTake)
	c, _ := count(in, ptx.Unused)
	fmt.Fprintf(&sb, "%d audio files: %d used, %d old takes, %d unused\n\n", len(in.Files), a, b, c)
	fmt.Fprintf(&sb, "%-8s  %s  %7s  %7s  %-16s  %s\n", "STATUS", fit("FILE", 38), "LENGTH", "HEARD", "CREATED", "WHERE")
	for _, f := range in.Files {
		st := map[ptx.Usage]string{ptx.InUse: "used", ptx.OldTake: "old take", ptx.Unused: "unused"}[f.Usage]
		h := "-"
		if f.Usage == ptx.InUse {
			h = clock(f.Heard)
		}
		fmt.Fprintf(&sb, "%-8s  %s  %7s  %7s  %-16s  %s", st, fit(f.Name, 38), clock(f.Seconds), h, date(f), where(f))
		if f.Missing {
			sb.WriteString("   MISSING ON DISK")
		}
		sb.WriteString("\n")
	}
	if len(in.Unknown) > 0 {
		fmt.Fprintf(&sb, "\nIN THE AUDIO FOLDER BUT NOT IN THE SESSION (%d)\n", len(in.Unknown))
		for _, n := range in.Unknown {
			sb.WriteString("  " + n + "\n")
		}
	}
	return sb.String()
}

// Takes lists what was recorded or imported but is not heard.
func Takes(in *ptx.Info) string {
	s, _ := TakesIndex(in)
	return s
}

// TakesIndex is Takes, with the file each line of the text is about.
func TakesIndex(in *ptx.Info) (string, map[int]string) {
	at := map[int]string{}
	var sb strings.Builder
	part := func(u ptx.Usage, title, help, pos string) {
		var l []ptx.FileInfo
		sec := 0.0
		for _, f := range in.Files {
			if f.Usage == u {
				l = append(l, f)
				sec += f.Seconds
			}
		}
		fmt.Fprintf(&sb, "%s: %d files, %s\n%s\n\n", title, len(l), clock(sec), help)
		if len(l) == 0 {
			return
		}
		sort.SliceStable(l, func(a, b int) bool { return l[a].Created.Before(l[b].Created) })
		fmt.Fprintf(&sb, "  %s  %7s  %-16s  %s\n", fit("FILE", 38), "LENGTH", "CREATED", pos)
		for _, f := range l {
			at[strings.Count(sb.String(), "\n")] = f.Name
			miss := ""
			if f.Missing {
				miss = "   MISSING ON DISK"
			}
			fmt.Fprintf(&sb, "  %s  %7s  %-16s  %s%s\n", fit(f.Name, 38), clock(f.Seconds), date(f), where(f), miss)
		}
		sb.WriteString("\n")
	}
	part(ptx.OldTake, "OLD TAKES", "On a playlist that is no longer shown on any track.", "POSITION AND PLAYLIST")
	part(ptx.Unused, "UNUSED AUDIO", "In the session's clip list, but placed nowhere.", "RECORDED AT")
	if in.AudioDir != "" && len(in.Unknown) > 0 {
		fmt.Fprintf(&sb, "NOT IN THIS SESSION: %d files\nIn the audio folder, but this .ptx does not mention them (another version may).\n\n", len(in.Unknown))
		for _, n := range in.Unknown {
			at[strings.Count(sb.String(), "\n")] = n
			sb.WriteString("  " + n + "\n")
		}
	}
	return sb.String(), at
}

// Full is the whole report, for saving.
func Full(in *ptx.Info, version string) string {
	bar := strings.Repeat("=", 78)
	return "FLPTX " + version + " session report\n" + bar + "\n\n" + Overview(in) + "\n" + bar + "\nMIXER\n" + bar + "\n\n" + Mixer(in) +
		bar + "\nPLUG-INS\n" + bar + "\n\n" + PluginsText(in) + "\n" + bar + "\nAUDIO FILES\n" + bar + "\n\n" + Files(in) + "\n" + bar + "\nUNUSED TAKES\n" + bar + "\n\n" + Takes(in)
}
