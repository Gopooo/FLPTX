package stems

import "testing"

func TestHole(t *testing.T) {
	one := make([]float32, blockLen)
	for i := range one {
		one[i] = 1
	}
	s := &source{ch: 1, frames: 3000}
	p := &Player{rate: 48000, master: 1, srcs: []*source{s}, blocks: map[blockKey]*block{{s, 0}: {data: one}},
		tracks: []*ptrack{{name: "Lead", clips: []PlayerClip{{Len: 3000, Env: -1, Side: -1}}}}}
	p.view.Tracks = make([]PlayerTrack, 1)
	quiet := func() (n int) {
		for i, v := range p.mix(0, 3000, nil) {
			if i%2 == 0 && v == 0 {
				n++
			}
		}
		return
	}
	if n := quiet(); n != 0 {
		t.Fatal("silent before:", n)
	}
	p.Hole("lead", 1001, 2003)
	if n := quiet(); n != 1002 {
		t.Fatal("hole of", n)
	}
	if out := p.mix(1000, 2, nil); out[0] == 0 || out[2] != 0 {
		t.Fatal("hole not at its place", out)
	}
	p.Hole("", 0, 0)
	if n := quiet(); n != 0 {
		t.Fatal("still silent:", n)
	}
}
