package ptx

import "testing"

func TestReadSettings(t *testing.T) {
	at := []byte(`<ATJUCE><PARAM id="KeyP" value="10.0"/><PARAM id="ScaP" value="1.0"/><PARAM id="RetK" value="22.42"/><PARAM id="ATyP" value="1.0"/></ATJUCE>`)
	s := readSettings(Plugin{Code: "JptrATLvZTat"}, at)
	want := map[string]string{"Key": "Bb", "Scale": "Minor", "Retune speed": "22.4 ms", "Input type": "Alto/Tenor"}
	for _, x := range s {
		if w, ok := want[x.Name]; ok && w != x.Value {
			t.Errorf("%s = %s, want %s", x.Name, x.Value, w)
		}
		delete(want, x.Name)
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
	if s := readSettings(Plugin{Code: "JptrATunZTat"}, []byte(`ScaleGivenKey="0" ScaleGivenScale="2"`)); len(s) != 2 || s[0].Value != "C" || s[1].Value != "Chromatic" {
		t.Error(s)
	}
	if s := readSettings(Plugin{Code: "ksWV117698EO"}, []byte(`<Preset Name="Start Me Up" GenericType="1176">`)); len(s) != 1 || s[0].Value != "Start Me Up" {
		t.Error(s)
	}
	if s := readSettings(Plugin{Code: "FabFFC2pFC2p"}, []byte("FabFilter Preset Name\x00\x00\x8f\x01\x02junk\x00")); len(s) != 0 {
		t.Error("binary taken for a preset name:", s)
	}
}
