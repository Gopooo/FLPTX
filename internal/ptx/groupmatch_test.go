package ptx

import "testing"

func TestMatchGroups(t *testing.T) {
	l := make([]*pblock, 4)
	for i := range l {
		l[i] = &pblock{off: i}
	}
	// id 0 and 2 are windows on content 1 (stereo), id 1 is content 0, id 3 content 2
	gs := []ptGroup{{id: 0}, {id: 0, ch: 1}, {id: 1}, {id: 2}, {id: 2, ch: 1}, {id: 3}}
	if !matchGroups(gs, []int{1, 0, 1, 2}, l) {
		t.Fatal("table refused")
	}
	for i, w := range []int{1, 2, 0, 1, 2, 3} {
		if gs[i].list != l[w] {
			t.Errorf("group %d: playlist %d, want %d", i, gs[i].list.off, w)
		}
	}
	if matchGroups(gs, []int{1, 0, 1, 2}, l[:3]) {
		t.Error("a table that does not add up must be refused")
	}
}

func TestCentreMono(t *testing.T) {
	mk := func(p ...float64) *Mixer {
		m := &Mixer{Tracks: []MixTrack{{Outputs: []Output{{Pan: 0}}}}} // stereo
		for _, v := range p {
			m.Tracks = append(m.Tracks, MixTrack{Outputs: []Output{{Pan: v, mono: true}}})
		}
		return m
	}
	a, b := mk(-1, -1, -1), mk(-1, -1, -1, 0.2)
	a.centreMono()
	b.centreMono()
	if a.Centred != 3 || a.Tracks[1].Outputs[0].Pan != 0 || b.Centred != 0 || b.Tracks[1].Outputs[0].Pan != -1 {
		t.Fatal("wrong pans", a, b)
	}
}
