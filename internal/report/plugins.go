package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

// PluginRow is one plug-in of the session, with every track it is on.
type PluginRow struct {
	Name     string
	Maker    string
	Uses     int      // instances
	Off      int      // instances switched off in Pro Tools
	Tracks   []string // in mixer order, each once
	FL       string   // what it becomes in FL with the chosen option
	Same     bool     // FL gets the same plug-in
	Presets  []string // preset names seen on its instances
	Readable bool     // some settings could be read
	rank     int
}

var makers = []struct{ prefix, name string }{
	{"ksWV", "Waves"}, {"FabF", "FabFilter"}, {"Jptr", "Antares"}, {"VSTw", "Universal Audio"},
	{"SToy", "Soundtoys"}, {"Digi", "Avid"}, {"Avid", "Avid"}, {"MCSP", "McDSP"}, {"sftb", "Softube"},
}

func maker(code string) string {
	for _, m := range makers {
		if strings.HasPrefix(code, m.prefix) {
			return m.name
		}
	}
	return ""
}

// Plugins lists the session's plug-ins, the most used first.
func Plugins(in *ptx.Info, mode flp.PluginMode) []PluginRow {
	m := in.Audio.Mixer
	if m == nil {
		return nil
	}
	rows := map[string]*PluginRow{}
	var order []string
	for _, t := range m.Tracks {
		for _, p := range t.Plugins {
			n := pluginName(in, p)
			r, ok := rows[n]
			if !ok {
				r = &PluginRow{Name: n, Maker: maker(p.Code)}
				rows[n] = r
				order = append(order, n)
			}
			r.Uses++
			if !p.Active {
				r.Off++
			}
			if len(r.Tracks) == 0 || r.Tracks[len(r.Tracks)-1] != t.Name {
				r.Tracks = append(r.Tracks, t.Name)
			}
			for _, s := range p.Settings {
				if s.Name == "Preset" && !contains(r.Presets, s.Value) {
					r.Presets = append(r.Presets, s.Value)
				}
			}
			r.Readable = r.Readable || len(p.Settings) > 0 || len(p.Bands) > 0
			// what it becomes: the best of its instances (same plug-in, then an FL effect)
			names, same, carried := []string(nil), false, false
			if in.Side == nil {
				names, same, carried = flp.FLPlan(p, t.Name, mode)
			}
			rank, fl := 0, "-"
			switch {
			case same && carried:
				rank, fl = 3, "Same plug-in, with its settings"
			case same:
				rank, fl = 2, "Same plug-in (set it by hand)"
			case len(names) > 0:
				rank, fl = 1, strings.Join(names, " + ")
			}
			if rank > r.rank {
				r.rank, r.FL, r.Same = rank, fl, same
			} else if r.FL == "" {
				r.FL = fl
			}
		}
	}
	var out []PluginRow
	for _, n := range order {
		out = append(out, *rows[n])
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Uses > out[b].Uses })
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// PluginsText is the plug-in list as text, for the report.
func PluginsText(in *ptx.Info) string {
	rows := Plugins(in, flp.PluginsMixed)
	var sb strings.Builder
	n := 0
	for _, r := range rows {
		n += r.Uses
	}
	fmt.Fprintf(&sb, "%d plug-ins, %d instances\n\n", len(rows), n)
	fmt.Fprintf(&sb, "%-30s  %-16s  %4s  %s\n", "PLUG-IN", "MAKER", "USES", "TRACKS")
	for _, r := range rows {
		uses := fmt.Sprint(r.Uses)
		if r.Off > 0 {
			uses += fmt.Sprintf(" (%d off)", r.Off)
		}
		fmt.Fprintf(&sb, "%-30s  %-16s  %4s  %s\n", fit(r.Name, 30), r.Maker, uses, strings.Join(r.Tracks, ", "))
		if len(r.Presets) > 0 {
			fmt.Fprintf(&sb, "%-30s  presets: %s\n", "", strings.Join(r.Presets, ", "))
		}
	}
	return sb.String()
}
