package stems

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

var playlistNo = regexp.MustCompile(`\.\d{2,3}$`)

// oldTakes are the recordings that are only on playlists no track shows any more, on lanes named after their track.
// A take that several playlists have at the same place is there once.
func oldTakes(au *ptx.PTXAudio) []stem {
	low := strings.ToLower
	heard := map[string]bool{}
	old := &ptx.PTXAudio{}
	for _, l := range au.Lines {
		if l.Inactive {
			l.Inactive = false
			old.Lines = append(old.Lines, l)
			continue
		}
		for _, c := range l.Clips {
			heard[low(c.File)] = true
		}
	}
	type key struct {
		side int
		file string
		at   int64 // where the file starts
		st   float64
	}
	var order []string
	mono := map[string][]ptx.AudioClip{}
	var out []stem
	seen := map[key][]*ptx.AudioClip{}
	pick := func(side int, clips []ptx.AudioClip) (kept []*ptx.AudioClip) {
		for _, c := range clips {
			if c.Length <= 0 || c.Fade || heard[low(c.File)] {
				continue
			}
			c.Muted, c.FadeIn, c.FadeOut = false, 0, 0
			k := key{side, low(c.File), c.Start - c.SrcOffset, c.Stretch}
			joined := false
			for _, o := range seen[k] {
				if c.Start <= o.Start+o.Length && o.Start <= c.Start+c.Length {
					if d := o.Start - c.Start; d > 0 && c.Stretch == 0 {
						o.Start, o.SrcOffset, o.Length = c.Start, c.SrcOffset, o.Length+d
					}
					if c.Stretch == 0 {
						o.Length = max(o.Length, c.Start+c.Length-o.Start)
					}
					joined = true
					break
				}
			}
			if !joined {
				x := c
				seen[k] = append(seen[k], &x)
				kept = append(kept, &x)
			}
		}
		return
	}
	type pair struct {
		name string
		l, r []*ptx.AudioClip
	}
	var pairs []pair
	for _, t := range tracks(old) {
		name := playlistNo.ReplaceAllString(strings.TrimSpace(t.name), "")
		if len(t.lines) == 2 {
			pairs = append(pairs, pair{name, pick(1, t.lines[0].Clips), pick(2, t.lines[1].Clips)})
		} else {
			pairs = append(pairs, pair{name, pick(0, t.lines[0].Clips), nil})
		}
	}
	list := func(l []*ptx.AudioClip) (c []ptx.AudioClip) {
		for _, x := range l {
			c = append(c, *x)
		}
		return
	}
	n := map[string]int{}
	lane := func(name string, lines ...ptx.AudioLine) {
		n[name]++
		out = append(out, stem{name: fmt.Sprintf("%s old %d", name, n[name]), of: name, lines: lines})
	}
	for _, t := range pairs {
		if t.r != nil {
			lane(t.name, ptx.AudioLine{Clips: list(t.l)}, ptx.AudioLine{Channel: 1, Clips: list(t.r)})
		} else if len(t.l) > 0 {
			if mono[t.name] == nil {
				order = append(order, t.name)
			}
			mono[t.name] = append(mono[t.name], list(t.l)...)
		}
	}
	for _, name := range order {
		c := mono[name]
		sort.SliceStable(c, func(a, b int) bool { return c[a].Start < c[b].Start })
		for _, l := range ptx.PackLanes(c) {
			lane(name, ptx.AudioLine{Clips: l})
		}
	}
	return out
}

// Listen chooses the tracks that are heard, whatever their mute and solo, and without changing them: it is not saved
// and does not go in what is made from the session. An empty list goes back to the mix.
func (p *Player) Listen(on []bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.only = nil; len(on) == len(p.tracks) && len(on) > 0 {
		p.only = on
	}
}

// Peaks draws the waveforms of some sources: those of the old takes are not made when a session is opened.
func (p *Player) Peaks(list []int) [][]string {
	out := make([][]string, len(list))
	var wg sync.WaitGroup
	busy := make(chan bool, 4)
	for i, n := range list {
		p.mu.Lock()
		ok := n >= 0 && n < len(p.srcs)
		var s *source
		if ok {
			s = p.srcs[n]
		}
		p.mu.Unlock()
		if !ok {
			continue
		}
		wg.Add(1)
		busy <- true
		go func() {
			defer func() { <-busy; wg.Done() }()
			out[i] = s.peaks()
		}()
	}
	wg.Wait()
	return out
}
