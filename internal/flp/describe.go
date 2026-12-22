package flp

import (
	"fmt"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

// FLEquivalent names the FL Studio effects that stand in for a Pro Tools plug-in, nil when there
// is none.
func FLEquivalent(p ptx.Plugin, track string) []string {
	r, _, _ := FLPlan(p, track, PluginsFL)
	return r
}

// FLPlan tells what FLPTX puts in FL for a plug-in with this mode: the session's own plug-in
// (same, with carried telling whether its settings come along) or FL's effects.
func FLPlan(p ptx.Plugin, track string, mode PluginMode) (names []string, same, carried bool) {
	if v, c, ok := sameVST(p, mode); ok {
		return []string{v.label}, true, c
	}
	if mode == PluginsSame {
		return nil, false, false
	}
	fx, ok := convertPlugin(p, track, false, 120)
	if !ok {
		return nil, false, false
	}
	for _, f := range fx {
		names = append(names, f.plugin)
	}
	return names, false, false
}

// TrackKind gives the kind FLPTX colours a track with, and its colour as #rrggbb.
func TrackKind(name string, stereo bool) (string, string) {
	k := kinds[trackKind(name, stereo, false)]
	return k.name, fmt.Sprintf("#%02x%02x%02x", k.r, k.g, k.b)
}
