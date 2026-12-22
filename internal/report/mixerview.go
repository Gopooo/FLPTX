package report

import (
	"fmt"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

// Strip is one mixer track, for a visual mixer.
type Strip struct {
	Name    string
	Kind    string
	Color   string
	Clips   int
	DB      float64 // fader, -200 for -inf
	Pan     float64 // -1..1
	Muted   bool
	Output  string
	Sends   []Send
	Plugins []PluginInfo
	Auto    bool // the fader is automated
}

// Send is a send of a strip.
type Send struct {
	To  string
	DB  float64
	Off bool
	// Throws counts the moments an automated send opens (delay throws), 0 if not automated.
	Throws int
	Auto   bool
}

// PluginInfo describes a plug-in of a strip.
type PluginInfo struct {
	Name    string
	Active  bool
	Details []string // EQ bands, as text
	FL      []string // the FL Studio effects that replace it
	Same    bool     // FL gets the same plug-in
	Carried bool     // ... with its settings
	// Settings are the controls read from the session (key, preset, threshold...).
	Settings []ptx.Setting
}

// MixerStrips is the mixer of a session, strip by strip.
func MixerStrips(in *ptx.Info, mode flp.PluginMode) []Strip {
	m := in.Audio.Mixer
	if m == nil {
		return nil
	}
	clips, stereo := map[string]int{}, map[string]bool{}
	for i, l := range in.Audio.Lines {
		if !l.Inactive && l.Channel == 0 {
			clips[l.Name] += len(l.Clips)
		}
		if i > 0 && in.Audio.Lines[i-1].Name == l.Name {
			stereo[l.Name] = true
		}
	}
	target := func(o ptx.Output) string {
		if o.Target >= 0 {
			return m.Tracks[o.Target].Name
		}
		return o.Bus
	}
	shape := []string{"bell", "low shelf", "low cut", "high shelf", "high cut", "notch", "band pass", "tilt"}
	fed := map[int]bool{} // tracks other tracks send or output to
	for _, t := range m.Tracks {
		for _, o := range t.Outputs {
			fed[o.Target] = true
		}
	}
	var out []Strip
	for ti, t := range m.Tracks {
		kind, col := flp.TrackKind(t.Name, stereo[t.Name])
		s := Strip{Name: t.Name, Kind: kind, Color: col, Clips: clips[t.Name], DB: -200, Auto: t.Volume != nil}
		switch {
		case clips[t.Name] > 0:
		case fed[ti]:
			s.Kind, s.Color = "Bus / aux", "#6b7280"
		default:
			s.Kind, s.Color = "Empty track", "#3a4152"
		}
		for i, o := range t.Outputs {
			if i == 0 {
				s.DB, s.Pan, s.Muted, s.Output = max(o.DB, -200), o.Pan, o.Muted, target(o)
				continue
			}
			s.Sends = append(s.Sends, Send{To: target(o), DB: max(o.DB, -200), Off: o.Muted, Throws: throws(o), Auto: o.MuteAuto != nil || o.LevelAuto != nil})
		}
		for _, p := range t.Plugins {
			pi := PluginInfo{Name: pluginName(in, p), Active: p.Active, Settings: p.Settings}
			if in.Side == nil {
				pi.FL, pi.Same, pi.Carried = flp.FLPlan(p, t.Name, mode)
			}
			for _, b := range p.Bands {
				n := "band"
				if b.Shape >= 0 && b.Shape < len(shape) {
					n = shape[b.Shape]
				}
				if b.Shape == 2 || b.Shape == 4 {
					pi.Details = append(pi.Details, fmt.Sprintf("%s %.0f Hz", n, b.Freq))
				} else {
					pi.Details = append(pi.Details, fmt.Sprintf("%s %.0f Hz %+.1f dB Q %.2f", n, b.Freq, b.Gain, b.Q))
				}
			}
			s.Plugins = append(s.Plugins, pi)
		}
		out = append(out, s)
	}
	return out
}

// throws counts how many times an automated send opens.
func throws(o ptx.Output) int {
	n := 0
	for i := 1; i < len(o.MuteAuto); i++ {
		if o.MuteAuto[i].DB < 0.5 && o.MuteAuto[i-1].DB >= 0.5 {
			n++
		}
	}
	return n
}
