package stems

import (
	"fmt"
	"math"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// AddFile makes a new sound of the audio folder known to the player, and gives its number in the view.
func (p *Player) AddFile(path, name string) (int, PlayerSource, error) {
	w, err := wav.Open(path)
	if err != nil {
		return 0, PlayerSource{}, err
	}
	if w.Frames < 1 || w.Rate != p.rate {
		return 0, PlayerSource{}, fmt.Errorf("%s is empty, or not at %d Hz", name, p.rate)
	}
	s := &source{files: []*wav.File{w}, names: []string{name}, ch: min(2, w.Channels), frames: w.Frames}
	v := PlayerSource{Key: name + "|", Frames: s.frames, Ch: s.ch, Peaks: s.peaks()}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.srcs = append(p.srcs, s)
	p.view.Sources = append(p.view.Sources, PlayerSource{Key: v.Key, Frames: v.Frames, Ch: v.Ch})
	return len(p.srcs) - 1, v, nil
}

// Hole silences a part of a track, the one that is being recorded again, without changing the track. to <= from
// ends it.
func (p *Player) Hole(track string, from, to int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hole = hole{}
	for i, t := range p.tracks {
		if !t.take && strings.EqualFold(t.name, track) {
			p.hole = hole{i, from, to}
		}
	}
}

// SaveTo puts the tracks as they are now in the player in a project it was opened from.
func (p *Player) SaveTo(pr *ptx.Project) {
	p.mu.Lock()
	defer p.mu.Unlock()
	at := map[string]*ptx.ProjectTrack{}
	for i := range pr.Tracks {
		at[strings.ToLower(pr.Tracks[i].Name)] = &pr.Tracks[i]
	}
	for i, t := range p.tracks {
		x := at[strings.ToLower(t.name)]
		if t.take || x == nil {
			continue
		}
		x.DB = math.Round((p.view.Tracks[i].DB+t.vol)*100) / 100
		x.Pan, x.Muted, x.Clips = t.pan/100, t.mute, nil
		for _, c := range t.clips {
			s := p.srcs[c.Src]
			q := ptx.ProjectClip{Name: c.Name, File: s.names[0], Start: c.Start, Length: c.Len, Offset: s.filePos(c.Off), FadeIn: c.In, FadeOut: c.Out, Gain: c.Gain, Muted: c.Muted}
			if c.Env >= 0 {
				q.Curve = p.envs[c.Env]
			}
			if x.Stereo && c.Side >= 0 {
				q.Side = []string{"L", "R"}[c.Side]
			}
			x.Clips = append(x.Clips, q)
		}
	}
}
