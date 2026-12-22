package flp

import "testing"

func TestTrackKind(t *testing.T) {
	for _, c := range []struct {
		name   string
		stereo bool
		want   int
	}{
		{"Final BB_[808] Grime (Drillers)", true, kindBeat}, {"AP_BWB WAVE 4 VOX (17)", true, kindBeat},
		{"Lead 9.dup1", false, kindLead}, {"VERSE LEAD", false, kindLead}, {"HK LD", false, kindLead},
		{"HK DBL", false, kindDouble}, {"VRS DBL", false, kindDouble}, {"AD LIB 1", false, kindAdlib},
		{"RICH ADLIB", false, kindAdlib}, {"EFX 1 P", true, kindFX}, {"RADIO", false, kindFX},
		{"Final BB_FX07 - WHOOSH", true, kindFX}, {"Audio 1.dup3", false, kindLead}, {"Instrumental", false, kindBeat},
		{"RICH LD 1.1.cm", false, kindLead}, {"Mustard bongo", true, kindBeat},
	} {
		if k := trackKind(c.name, c.stereo, false); k != c.want {
			t.Errorf("%s: %s, want %s", c.name, kinds[k].name, kinds[c.want].name)
		}
	}
	if trackKind("Lead 1", false, true) != kindTakes {
		t.Error("recovered takes must be grey")
	}
}
