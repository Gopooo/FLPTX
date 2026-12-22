package report

import (
	"github.com/alengaa/ptx-to-flp/internal/flp"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

func TestMixerStrips(t *testing.T) {
	in := &ptx.Info{PluginNames: map[string]string{}, Audio: &ptx.PTXAudio{
		Lines: []ptx.AudioLine{{Name: "Lead", Clips: []ptx.AudioClip{{Length: 1}, {Length: 1}}}},
		Mixer: &ptx.Mixer{Tracks: []ptx.MixTrack{
			{Name: "Lead", Outputs: []ptx.Output{{Bus: "Vox", Target: 1, DB: -3, Pan: 0.5}, {Bus: "Verb", Target: 3, DB: -12}}},
			{Name: "Vox bus", Outputs: []ptx.Output{{Bus: "Out 1-2", Target: -1}}},
			{Name: "Old", Outputs: []ptx.Output{{Bus: "Out 1-2", Target: -1, Muted: true}}},
			{Name: "Verb", Outputs: []ptx.Output{{Bus: "Out 1-2", Target: -1}}},
		}}}}
	s := MixerStrips(in, flp.PluginsFL)
	if len(s) != 4 || s[0].Clips != 2 || s[0].Output != "Vox bus" || len(s[0].Sends) != 1 || s[0].Sends[0].DB != -12 || s[0].Pan != 0.5 {
		t.Fatalf("%+v", s[0])
	}
	if s[1].Kind != "Bus / aux" || s[2].Kind != "Empty track" || !s[2].Muted || s[3].Kind != "Bus / aux" {
		t.Errorf("%s / %s", s[1].Kind, s[2].Kind)
	}
}
