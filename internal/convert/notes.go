package convert

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/sound"
	"github.com/alengaa/ptx-to-flp/internal/stretch"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// played is a note where it plays in the song. Times are ticks; until is where its pattern clip stops.
type played struct {
	flp.Note
	at, end int
}

// part is what a channel plays from notes.
type part struct {
	channel int
	notes   []played
	clips   []span // the pattern clips it plays in
	slides  []played
}

// span is a pattern clip, in ticks.
type span struct{ start, end, pattern int }

// parts lists the channels that play notes, with their notes in time order.
func parts(p *flp.Project) []*part {
	by := map[int]*part{}
	for _, t := range p.Pats {
		if t.Muted || p.Tracks[t.Track].Off {
			continue
		}
		for _, n := range p.Notes[t.Pattern] {
			c := p.Channels[n.Channel]
			if c == nil || n.Start < t.From || n.Start >= t.To { // a note that began before the clip is not heard
				continue
			}
			x := by[n.Channel]
			if x == nil {
				x = &part{channel: n.Channel}
				by[n.Channel] = x
			}
			at := t.Start + n.Start - t.From
			end := at + n.Length
			if n.Length > 0 {
				end = min(end, t.Start+t.To-t.From)
			}
			if k := len(x.clips); k == 0 || x.clips[k-1].start != t.Start {
				x.clips = append(x.clips, span{t.Start, t.Start + t.To - t.From, t.Pattern})
			}
			if n.Slide {
				x.slides = append(x.slides, played{Note: n, at: at, end: end})
				continue
			}
			x.notes = append(x.notes, played{Note: n, at: at, end: end})
		}
	}
	var l []*part
	for _, x := range by {
		if len(x.notes) > 0 {
			sort.SliceStable(x.slides, func(i, j int) bool { return x.slides[i].at < x.slides[j].at })
			sort.SliceStable(x.notes, func(i, j int) bool { return x.notes[i].at < x.notes[j].at })
			l = append(l, x)
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].channel < l[j].channel })
	return l
}

// envSeconds turns a time of FL Studio's envelope to seconds. The ends of the knob are sure, what is between is not.
func envSeconds(v int) float64 {
	x := math.Max(0, float64(v-100)) / 65436
	return 10 * x * x * x
}

// slidePath is the pitch of a note over time (in ticks), in cents, when slide notes start while it is held; nil
// when none does. The pitch moves in a straight line for as long as the slide note lasts.
func slidePath(c *flp.Channel, n played, slides []played, cents int) func(float64) float64 {
	type step struct{ at, end, to float64 }
	var l []step
	for _, s := range slides {
		if s.at >= n.at && (s.at < n.end || n.end <= n.at) {
			l = append(l, step{float64(s.at), float64(max(s.end, s.at+1)), float64((s.Key-c.Root)*100 + s.Fine*10 + c.Cents)})
		}
	}
	if len(l) == 0 {
		return nil
	}
	return func(t float64) float64 {
		v := float64(cents)
		for i, s := range l {
			if t < s.at {
				break
			}
			u := math.Min(t, s.end)
			if i+1 < len(l) {
				u = math.Min(u, l[i+1].at)
			}
			v += (s.to - v) * (u - s.at) / (s.end - s.at)
		}
		return v
	}
}

// playSample plays the notes of a sample channel, from the start of the song.
func playSample(p *flp.Project, x *part, all []*part, s *wav.Sound) *wav.Sound {
	const sr = ptx.SessionRate
	c := p.Channels[x.channel]
	tick := 60 / p.BPM / float64(p.PPQ) * sr
	ch := s.Channels
	if ch > 2 {
		s = firstTwo(s)
		ch = 2
	}
	out := ch
	for _, n := range x.notes {
		if n.Pan != 0 {
			out = 2
		}
	}
	// the notes that stop others: those of a channel that cuts the group this one is in
	var stops []int
	for _, y := range all {
		if y == x && c.Mono || c.CutBy > 0 && p.Channels[y.channel].Cut == c.CutBy {
			for _, n := range y.notes {
				stops = append(stops, n.at)
			}
		}
	}
	sort.Ints(stops)
	pitched := map[int][]float32{}
	var d []float32
	for _, n := range x.notes {
		cents := (n.Key-c.Root)*100 + n.Fine*10 + c.Cents
		v, ok := pitched[cents]
		if !ok {
			speed := math.Exp2(float64(cents)/1200) * float64(s.Rate) / sr
			if math.Abs(speed-1) < 1e-9 {
				v = s.Data
			} else {
				v = stretch.Resample(s.Data, ch, speed)
			}
			pitched[cents] = v
		}
		start := int(math.Round(float64(n.at) * tick))
		if path := slidePath(c, n, x.slides, cents); path != nil { // this one moves to other keys
			most := 120 * sr
			if c.Env.On && n.end > n.at {
				most = int((float64(n.end-n.at)*tick + envSeconds(c.Env.Release)*sr) + .01*sr)
			}
			v = stretch.Glide(s.Data, ch, most, func(i int) float64 {
				return math.Exp2(path(float64(n.at)+float64(i)/tick)/1200) * float64(s.Rate) / sr
			})
		}
		length := len(v) / ch
		held := math.Inf(1)
		if n.end > n.at {
			held = float64(n.end-n.at) * tick
		}
		e := c.Env
		var delay, attack, hold, decay, release, sustain float64
		if e.On {
			delay, attack, hold, decay, release = envSeconds(e.Delay)*sr, envSeconds(e.Attack)*sr, envSeconds(e.Hold)*sr, envSeconds(e.Decay)*sr, envSeconds(e.Release)*sr
			sustain = math.Min(1, float64(e.Sustain)/128)
			if e.Hold >= 65536 {
				hold = math.Inf(1)
			}
			release = math.Max(release, .002*sr) // never a click
			if !math.IsInf(held, 1) {
				length = min(length, int(held+release)+1)
			}
		}
		stop := math.Inf(1)
		if k := sort.SearchInts(stops, n.at+1); k < len(stops) {
			stop = float64(stops[k]-n.at) * tick
			length = min(length, int(stop+.003*sr)+1)
		}
		shape := func(t float64) float64 {
			t -= delay
			switch {
			case t < 0:
				return 0
			case t < attack:
				return t / attack
			case t < attack+hold:
				return 1
			case t < attack+hold+decay:
				return 1 - (1-sustain)*(t-attack-hold)/decay
			}
			return sustain
		}
		if n := (start + length) * out; n > len(d) {
			d = append(d, make([]float32, n-len(d))...)
		}
		l, r := n.Velocity, n.Velocity
		if out == 2 {
			l, r = l*math.Min(1, 1-n.Pan), r*math.Min(1, 1+n.Pan)
		}
		for i := 0; i < length; i++ {
			g := 1.0
			if e.On {
				if t := float64(i); t <= held {
					g = shape(t)
				} else {
					g = shape(held) * math.Max(0, 1-(t-held)/release)
				}
			}
			if t := float64(i); t > stop {
				g *= math.Max(0, 1-(t-stop)/(.003*sr))
			}
			if out == 1 {
				d[start+i] += float32(l*g) * v[i]
				continue
			}
			d[2*(start+i)] += float32(l*g) * v[i*ch]
			d[2*(start+i)+1] += float32(r*g) * v[i*ch+ch-1]
		}
	}
	return &wav.Sound{Rate: sr, Channels: out, Data: d}
}

// heard cuts what a channel plays where its pattern clips start. A clip is as long as the pattern clip, or as the
// sound that rings after it; the sound is made longer when it ends before.
func heard(p *flp.Project, x *part, s *wav.Sound, track int) (l []flp.Item) {
	at := func(ticks int) int {
		return int(math.Round(float64(ticks) * 60 / p.BPM / float64(p.PPQ) * float64(s.Rate)))
	}
	last := at(x.clips[len(x.clips)-1].end) * s.Channels
	if last > len(s.Data) {
		s.Data = append(s.Data, make([]float32, last-len(s.Data))...)
	}
	for i, c := range x.clips {
		a, b, least := at(c.start), len(s.Data)/s.Channels, at(c.end)
		if i+1 < len(x.clips) {
			b = min(b, at(x.clips[i+1].start))
		}
		for b > a && b > least && peak(s.Data[(b-1)*s.Channels:b*s.Channels]) < 1e-5 {
			b--
		}
		if b > a {
			name := p.PatNames[c.pattern]
			if name == "" {
				name = fmt.Sprintf("Pattern %d", c.pattern)
			}
			t := float64(a) / float64(s.Rate)
			l = append(l, flp.Item{Name: name, Channel: x.channel, Track: track, Start: t, Offset: t, Length: float64(b-a) / float64(s.Rate), Gain: 1})
		}
	}
	return l
}

// sideNotes gives the notes of a channel as they are in its sound.
func sideNotes(p *flp.Project, x *part) (l []ptx.SideNote) {
	tick := 60 / p.BPM / float64(p.PPQ) * ptx.SessionRate
	for _, n := range x.notes {
		end := n.end
		if end <= n.at { // a step
			end = n.at + max(1, p.PPQ/4)
		}
		a := int64(math.Round(float64(n.at) * tick))
		l = append(l, ptx.SideNote{S: a, L: int64(math.Round(float64(end)*tick)) - a, K: n.Key, V: max(1, min(127, int(math.Round(n.Velocity*100))))})
	}
	return l
}

// noteReport is what became of the channels that play notes.
type noteReport struct {
	samples, rendered, needs []string // channel names; needs are the instruments only FL Studio can play
	missing                  []string // samples
	lost                     []string // samples that cannot be read
	odd                      []string
	files                    map[int]string         // the sound of each channel
	notes                    map[int][]ptx.SideNote // of the channels in files
	silent                   map[int]bool           // those in files that have no sound
}

// laneOfNotes is the playlist line given to a channel that plays notes: one for each, after the real ones.
const laneOfNotes = 1000

// addNotes gives the project audio clips for its notes: samples are played here, in files of dir; instruments come
// from what FL Studio rendered, in renders. With show the others have a silent sound, to show their notes.
func addNotes(p *flp.Project, where func(string) string, dir, renders string, show bool, progress func(float64)) (r noteReport, err error) {
	r.files, r.notes, r.silent = map[int]string{}, map[int][]ptx.SideNote{}, map[int]bool{}
	l := parts(p)
	for i, x := range l {
		progress(float64(i) / float64(len(l)))
		c := p.Channels[x.channel]
		name := strings.TrimSpace(c.Name)
		if name == "" {
			name = fmt.Sprintf("Channel %d", x.channel+1)
		}
		var s *wav.Sound
		if f := renderFile(renders, x.channel); renders != "" {
			if w, err := wav.Read(f); err == nil && w.Channels > 0 && peak(w.Data) > 1e-5 {
				s = w
				if s.Channels > 2 {
					s = firstTwo(s)
				}
				if s.Rate != ptx.SessionRate {
					s = &wav.Sound{Rate: ptx.SessionRate, Channels: s.Channels, Data: stretch.Rate(s.Data, s.Channels, s.Rate, ptx.SessionRate)}
				}
				lower(s.Data, float32(math.Pow(10, -flp.ChannelDB/20))) // it was rendered at the level of a new channel
				r.rendered = append(r.rendered, name)
			}
		}
		if s == nil && c.Sample != "" && c.Kind == 0 {
			path := where(c.Sample)
			if path == "" {
				r.missing = append(r.missing, winBase(c.Sample))
				continue
			}
			m, _, err := sound.Read(path)
			if err != nil {
				r.lost = append(r.lost, filepath.Base(path)+" ("+err.Error()+")")
				continue
			}
			raw := &wav.Sound{Rate: m.Rate, Channels: m.Channels, Data: m.Data}
			if t := c.Time; t.Seconds != 0 || t.Cents != 0 || t.Times != 1 && t.Times != 0 {
				raw = applyStretch(raw, t)
			}
			s = playSample(p, x, l, raw)
			r.samples = append(r.samples, name)
			odd := append([]string(nil), c.Odd...)
			if len(x.slides) > 0 {
				odd = append(odd, "slides")
			}
			if e := c.Env; e.On && (e.Attack > 100 || e.Decay > 100 && e.Hold < 65536 || e.Release > 100 || e.Hold < 65536) {
				odd = append(odd, "times of the volume envelope")
			}
			if len(odd) > 0 {
				r.odd = append(r.odd, name+": "+strings.Join(odd, ", "))
			}
		}
		if s == nil {
			r.needs = append(r.needs, name)
			if !show {
				continue
			}
			r.silent[x.channel] = true
			s = &wav.Sound{Rate: ptx.SessionRate, Channels: 1}
		}
		if k := peak(s.Data); k > .999 { // room in the file, given back by the fader
			lower(s.Data, .999/k)
			c.DB += 20 * math.Log10(float64(k)/.999)
		}
		items := heard(p, x, s, laneOfNotes+x.channel)
		if len(items) == 0 {
			continue
		}
		f := filepath.Join(dir, fmt.Sprint(x.channel))
		if err = os.MkdirAll(f, 0o755); err != nil {
			return r, err
		}
		f = filepath.Join(f, safeName(name)+".wav")
		if err = wav.Write24(f, s.Rate, s.Channels, s.Data); err != nil {
			return r, err
		}
		c.Stretched = false
		r.notes[x.channel] = sideNotes(p, x)
		p.Tracks[laneOfNotes+x.channel] = flp.PlaylistTrack{Name: name}
		p.Items = append(p.Items, items...)
		r.files[x.channel] = f
	}
	return r, nil
}

// WriteNotes writes the notes of a project FLPTX opened as a MIDI file, one track per channel, after edit has
// changed its session; false when it has none.
func WriteNotes(session string, edit func(*ptx.PTXAudio), out string) (bool, error) {
	side := ptx.ReadSide(session)
	if side == nil || len(side.Played) == 0 {
		return false, nil
	}
	au, err := ptx.ReadPTXAudio(session)
	if err != nil {
		return false, err
	}
	tempo, err := ptx.ExtractTempo(session)
	if err != nil || len(tempo.Events) == 0 {
		return false, fmt.Errorf("the session has no tempo")
	}
	if edit != nil {
		edit(au)
	}
	const ppq = 960
	bpm := tempo.Events[0].BPM
	tick := func(at int64) int { return int(math.Round(float64(at) / ptx.SessionRate * bpm / 60 * ppq)) }
	type ev struct {
		at, order int
		b         [2]byte
	}
	type track struct {
		name string
		evs  []ev
	}
	var l []track
	for _, line := range au.Lines {
		if line.Inactive || line.Channel > 0 {
			continue
		}
		t := track{name: line.Name}
		for _, c := range line.Clips {
			if c.Muted {
				continue
			}
			for _, n := range side.Played[c.File] {
				if n.S < c.SrcOffset || n.S >= c.SrcOffset+c.Length {
					continue
				}
				a := c.Start + n.S - c.SrcOffset
				b := min(a+n.L, c.Start+c.Length)
				key := byte(max(0, min(127, n.K)))
				t.evs = append(t.evs, ev{tick(a), 1, [2]byte{key, byte(n.V)}}, ev{max(tick(b), tick(a)+1), 0, [2]byte{key, 0}})
			}
		}
		if len(t.evs) > 0 {
			l = append(l, t)
		}
	}
	if len(l) == 0 {
		return false, nil
	}
	be := binary.BigEndian
	var o bytes.Buffer
	chunk := func(id string, d []byte) {
		o.WriteString(id)
		binary.Write(&o, be, uint32(len(d)))
		o.Write(d)
	}
	vlq := func(d []byte, n int) []byte {
		v := []byte{byte(n & 127)}
		for n >>= 7; n > 0; n >>= 7 {
			v = append([]byte{byte(n&127) | 128}, v...)
		}
		return append(d, v...)
	}
	h := make([]byte, 6)
	be.PutUint16(h, 1)
	be.PutUint16(h[2:], uint16(len(l)+1))
	be.PutUint16(h[4:], ppq)
	chunk("MThd", h)
	us := uint32(math.Round(60e6 / bpm))
	chunk("MTrk", []byte{0, 0xff, 0x51, 3, byte(us >> 16), byte(us >> 8), byte(us), 0, 0xff, 0x2f, 0})
	for i, t := range l {
		c := byte(i % 16)
		if c == 9 { // the channel of drum kits
			c = 15
		}
		sort.SliceStable(t.evs, func(a, b int) bool {
			if t.evs[a].at != t.evs[b].at {
				return t.evs[a].at < t.evs[b].at
			}
			return t.evs[a].order < t.evs[b].order
		})
		d := append(vlq([]byte{0, 0xff, 3}, len(t.name)), t.name...)
		last := 0
		for _, e := range t.evs {
			d = append(vlq(d, e.at-last), 0x80|byte(e.order)<<4|c, e.b[0], e.b[1])
			last = e.at
		}
		chunk("MTrk", append(d, 0, 0xff, 0x2f, 0))
	}
	return true, os.WriteFile(out, o.Bytes(), 0o644)
}
