package stems

import (
	"encoding/base64"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// Player plays and edits a session live: the same mix as Bounce. Clips point into their audio
// files, which are never changed: cutting, trimming, moving, gain and fades only change the
// list of clips. The page holds that list and sends each track's again when it changes.
type Player struct {
	mu     sync.Mutex
	rate   int
	end    int64
	master float64 // headroom so the dry mix does not clip
	tracks []*ptrack
	srcs   []*source
	envs   []ptx.Envelope
	view   PlayerView

	hole hole   // while a take is recorded
	only []bool // see Listen

	bus []bus // by mixer track: the buses and masters, and any track no clip is on

	blocks map[blockKey]*block
	tick   int64
}

type hole struct { // a part of a track that is silent for now
	track    int
	from, to int64
}

type bus struct {
	mute, mute0 bool
	vol         float64 // dB, added to the session's
}

type blockKey struct {
	src *source
	n   int64
}

type block struct {
	data []float32
	used int64
}

const (
	blockLen  = 1 << 16 // frames
	maxBlocks = 320     // about 120 MB
	peakStep  = 256     // samples per point of the waveforms
)

// source is audio clips play: a file, a pair of files (left, right), or a part of one that
// Elastic Audio stretches or pitches, rendered in memory.
type source struct {
	files          []*wav.File
	names          []string // as registered in the session
	ch             int
	frames         int64
	mem            []int16
	base           int64 // rendered: where it starts in the file
	stretch, pitch float64
	amp            float64 // rendered: the level of a full-scale value of mem
	lost           bool    // the audio file is missing
}

type ptrack struct {
	name   string
	take   bool
	two    bool // a left and a right line in the session
	clips  []PlayerClip
	route  []int   // the mixer tracks after its own
	mix    int     // its own mixer track, -1 for none
	static float64 // faders on the way, dB
	curve  ptx.Envelope
	pans   []ptx.Envelope
	pan    float64
	mute   bool
	solo   bool
	vol    float64 // dB, set by the user

	mute0 bool // as saved
	pan0  float64
}

// PlayerView is what the timeline shows.
type PlayerView struct {
	Rate     int
	Length   int64 // samples
	BPM      float64
	Markers  []PlayerMarker
	Tracks   []PlayerTrack
	Sources  []PlayerSource
	Envs     []ptx.Envelope // drawn clip gain, positions in the file
	PeakStep int
	BusMuted []bool // by mixer track, as saved
	Missing  int    // clips whose audio file is missing
	Note     string
}

type PlayerMarker struct {
	Name string
	At   int64 // samples
}

type PlayerTrack struct {
	Name  string
	Take  bool   // a lane of takes that are not used, at the place they were recorded
	Old   bool   // of those, one of old playlists
	Of    string // and the track these were on
	Kind  string
	Color string
	Muted bool
	Mix   int // its mixer track, -1 for none
	Clips []PlayerClip

	Stereo  bool
	Inserts []PlayerInsert // the plug-ins, by name only: they are not heard
	Output  string
	DB, Pan float64 // the fader (dB) and the pan (-100 to 100) as saved
	Auto    bool    // the fader is automated
	PanAuto bool
}

type PlayerInsert struct {
	Name string
	Off  bool
}

type PlayerSource struct {
	Key     string // the same each time the session is opened
	Frames  int64
	Ch      int
	Base    int64   // position in the file of its start, for the drawn gain
	Stretch float64 // 0 when not stretched
	Missing bool
	Notes   []ptx.SideNote // for a channel that plays notes: they are shown instead of the waveform
	Peaks   []string       // base64, one per channel: a byte (0-255, square root) per PeakStep samples
}

// PlayerClip is a clip. All positions are in samples.
type PlayerClip struct {
	Name       string
	Src        int
	Start, Len int64
	Off        int64 // where it starts in its source
	In, Out    int64 // fades
	Gain       float64
	Env        int // drawn clip gain, added to Gain; -1 for none
	Side       int // -1 both; 0 or 1: a mono file on the left or right of a stereo track
	Muted      bool
}

// OpenPlayer reads a session for playing.
func OpenPlayer(ptxPath, audioDir string, progress func(float64)) (*Player, error) {
	if progress == nil {
		progress = func(float64) {}
	}
	au, err := ptx.ReadPTXAudio(ptxPath)
	if err != nil {
		return nil, err
	}
	if audioDir == "" {
		return nil, fmt.Errorf("no Audio Files folder found")
	}
	ts := tracks(au)
	if len(ts) == 0 {
		return nil, fmt.Errorf("no clips to play")
	}
	// unused takes: regions placed nowhere and recordings the session forgot, at the place
	// they were recorded, on lanes of their own (muted)
	nRegular := len(ts)
	ptx.AddDiskTakes(au, audioDir)
	extra := append(append([]ptx.AudioClip(nil), au.Unplaced...), au.DiskTakes...)
	sort.SliceStable(extra, func(a, b int) bool { return extra[a].Start < extra[b].Start })
	for i, lane := range ptx.PackLanes(extra) {
		ts = append(ts, stem{name: fmt.Sprintf("Unused takes %d", i+1), lines: []ptx.AudioLine{{Name: "takes", Clips: lane}}})
	}
	var end int64
	for _, t := range ts[:nRegular] { // takes at a guessed place far from the song do not count
		for _, l := range t.lines {
			for _, c := range l.Clips {
				if !c.Muted {
					end = max(end, c.Start+c.Length)
				}
			}
		}
	}
	keep := ts[:nRegular]
	for _, t := range ts[nRegular:] { // takes: only those inside the song
		var in []ptx.AudioClip
		for _, c := range t.lines[0].Clips {
			if c.Start >= 0 && c.Start+c.Length <= end+int64(au.SampleRate)*30 {
				in = append(in, c)
			}
		}
		if len(in) > 0 {
			t.lines = []ptx.AudioLine{{Name: t.lines[0].Name, Clips: in}}
			keep = append(keep, t)
			for _, c := range in {
				end = max(end, c.Start+c.Length)
			}
		}
	}
	if au.KeepEmpty { // lanes for the takes that will be replaced
		for n := len(keep) - nRegular + 1; n <= 16; n++ {
			keep = append(keep, stem{name: fmt.Sprintf("Unused takes %d", n), lines: []ptx.AudioLine{{Name: "takes"}}})
		}
	}
	nOld := len(keep)
	ts = append(keep, oldTakes(au)...)
	end += int64(au.SampleRate)
	sr := au.SampleRate
	p := &Player{rate: sr, end: end, master: 1, blocks: map[blockKey]*block{}}
	p.view = PlayerView{Rate: sr, Length: end, PeakStep: peakStep}
	if res, err := ptx.ExtractTempo(ptxPath); err == nil && len(res.Events) > 0 {
		ev := res.Events
		if g, ok := au.LeftoverTempo(ev); ok {
			ev = []ptx.TempoEvent{{BPM: g}}
		}
		p.view.BPM = ev[0].BPM
	}
	for _, mk := range au.Markers {
		beats := float64(mk.Ticks) / ptx.TicksPerBeat
		if p.view.BPM > 0 {
			p.view.Markers = append(p.view.Markers, PlayerMarker{mk.Name, int64(beats * 60 / p.view.BPM * float64(sr))})
		}
	}
	m := au.Mixer
	byName := map[string]int{}
	if m != nil {
		for i, t := range m.Tracks {
			if _, ok := byName[t.Name]; !ok {
				byName[t.Name] = i
			}
		}
	}
	if m != nil {
		for _, t := range m.Tracks {
			mu := len(t.Outputs) > 0 && t.Outputs[0].Muted
			p.bus = append(p.bus, bus{mute: mu, mute0: mu})
			p.view.BusMuted = append(p.view.BusMuted, mu)
		}
	}
	l := &loader{p: p, dir: audioDir, sr: sr, files: map[string]*wav.File{}, bySrc: map[string]int{}, rate: map[string]bool{}}
	known, missing := -1, 0
	for ti, t := range ts {
		progress(0.3 * float64(ti) / float64(len(ts)))
		if ti == nOld {
			known, missing = len(p.srcs), l.missing
		}
		pt := &ptrack{name: t.name, mix: -1, take: ti >= nRegular, two: len(t.lines) == 2}
		kind, col := flp.TrackKind(t.name, len(t.lines) == 2)
		view := PlayerTrack{Name: t.name, Kind: kind, Color: col, Stereo: len(t.lines) == 2}
		if i, ok := byName[t.name]; ok && m != nil && !pt.take {
			pt.static, _, _ = way(m, i)
			pt.mix, pt.route = i, route(m, i)[1:]
			pt.mute = len(m.Tracks[i].Outputs) == 0 || m.Tracks[i].Outputs[0].Muted
			if c := flp.FaderCurves(m, t.lines[:1]); len(c) > 0 {
				pt.curve = c[0]
			}
			for _, pl := range m.Tracks[i].Plugins {
				view.Inserts = append(view.Inserts, PlayerInsert{flp.PluginTitle(pl), !pl.Active})
			}
			if o := m.Tracks[i].Outputs; len(o) > 0 {
				pt.pans, pt.pan = o[0].PanAuto, o[0].Pan*100
				view.DB, view.Pan, view.Auto, view.PanAuto = max(o[0].DB, -144), pt.pan, m.Tracks[i].Volume != nil, pt.pans != nil
				view.Output = o[0].Bus
				if o[0].Target >= 0 {
					view.Output = m.Tracks[o[0].Target].Name
				}
			}
		}
		if pt.take {
			view.Take, view.Kind, view.Color, pt.mute = true, "Unused takes", "#8a8f9c", true
			if ti >= nOld {
				view.Old, view.Of, view.Kind = true, t.of, "Old takes"
				_, view.Color = flp.TrackKind(t.of, len(t.lines) == 2)
			}
		}
		pt.clips = l.clips(t)
		for _, c := range pt.clips {
			view.Stereo = view.Stereo || p.srcs[c.Src].ch == 2
		}
		pt.mute0, pt.pan0 = pt.mute, pt.pan
		view.Muted, view.Clips, view.Mix = pt.mute, pt.clips, pt.mix
		p.tracks = append(p.tracks, pt)
		p.view.Tracks = append(p.view.Tracks, view)
	}
	if known < 0 {
		known, missing = len(p.srcs), l.missing
	}
	l.missing = missing // an old take that is missing is not worth a word
	p.view.Envs = p.envs
	if side := ptx.ReadSide(ptxPath); side != nil {
		for i := range p.view.Sources {
			p.view.Sources[i].Notes = side.Played[strings.Trim(p.view.Sources[i].Key, "|")]
		}
	}
	p.view.Missing = l.missing
	if l.missing > 0 {
		p.view.Note = fmt.Sprintf("%d clips are silent: their audio file is missing.", l.missing)
	}
	if len(l.rate) > 0 {
		p.view.Note += fmt.Sprintf(" %d files are not at the session's sample rate and may play at the wrong speed.", len(l.rate))
	}
	// waveforms, a few files at a time
	var wg sync.WaitGroup
	var next, done atomic.Int64
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1)) - 1
				if i >= known {
					return
				}
				p.view.Sources[i].Peaks = p.srcs[i].peaks()
				progress(0.3 + 0.5*float64(done.Add(1))/float64(max(1, known)))
			}
		}()
	}
	wg.Wait()
	// headroom: the loudest moment of the mix as saved, at -1 dBFS at most
	var peak float64
	const chunk = 1 << 15
	for pos := int64(0); pos < end; pos += chunk {
		for _, v := range p.mix(pos, int(min(chunk, end-pos)), nil) {
			peak = math.Max(peak, math.Abs(float64(v)))
		}
		progress(0.8 + 0.2*float64(pos)/float64(end))
	}
	if lim := math.Pow(10, -1.0/20); peak > lim {
		p.master = lim / peak
	}
	progress(1)
	return p, nil
}

// loader turns the session's clips into player clips and their sources.
type loader struct {
	p       *Player
	dir     string
	sr      int
	files   map[string]*wav.File // by registered name; nil when missing
	bySrc   map[string]int
	missing int
	rate    map[string]bool
	sounds  map[string]*wav.Sound // the last files Elastic Audio needed
}

func (l *loader) file(name string) *wav.File {
	if f, ok := l.files[name]; ok {
		return f
	}
	var f *wav.File
	if p := ptx.FindAudioFile(l.dir, name); p != "" {
		f, _ = wav.Open(p)
	}
	if f != nil && f.Rate != l.sr {
		l.rate[name] = true
	}
	l.files[name] = f
	return f
}

func (l *loader) sound(path string) *wav.Sound {
	if s, ok := l.sounds[path]; ok {
		return s
	}
	if len(l.sounds) > 3 || l.sounds == nil {
		l.sounds = map[string]*wav.Sound{}
	}
	s, err := wav.Read(path)
	if err != nil {
		s = nil
	}
	l.sounds[path] = s
	return s
}

// clips joins the left and right clips of a stereo track that go together.
func (l *loader) clips(t stem) []PlayerClip {
	var out []PlayerClip
	if len(t.lines) == 1 {
		for _, c := range t.lines[0].Clips {
			out = l.add(out, -1, c)
		}
		return out
	}
	right := t.lines[1].Clips
	used := make([]bool, len(right))
	for _, c := range t.lines[0].Clips {
		mate := -1
		for i, r := range right {
			if !used[i] && r.Start == c.Start && r.Length == c.Length && r.SrcOffset == c.SrcOffset && r.Muted == c.Muted {
				mate = i
				break
			}
		}
		if mate >= 0 {
			used[mate] = true
			out = l.add(out, -1, c, right[mate])
		} else {
			out = l.add(out, 0, c)
		}
	}
	for i, r := range right {
		if !used[i] {
			out = l.add(out, 1, r)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Start < out[b].Start })
	return out
}

func (l *loader) add(out []PlayerClip, side int, cs ...ptx.AudioClip) []PlayerClip {
	c := cs[0]
	if c.Length <= 0 {
		return out
	}
	if len(cs) == 2 && cs[1].File == c.File { // both sides from one file
		cs = cs[:1]
	}
	pc := PlayerClip{Name: strings.TrimSuffix(c.RegionName, ".L"), Src: -1, Start: c.Start, Len: c.Length, Off: c.SrcOffset,
		In: c.FadeIn, Out: c.FadeOut, Env: -1, Side: side, Muted: c.Muted}
	if g := c.Gain; g != nil {
		if g.Flat(g[0].DB) {
			pc.Gain = max(g[0].DB, -144)
		} else {
			l.p.envs = append(l.p.envs, g)
			pc.Env = len(l.p.envs) - 1
		}
	}
	s := &source{stretch: c.Stretch, pitch: c.Pitch}
	key := ""
	for _, x := range cs {
		f := l.file(x.File)
		s.lost = s.lost || f == nil
		s.files, s.names = append(s.files, f), append(s.names, x.File)
		key += x.File + "|"
	}
	if s.lost { // nothing to hear, but the clip can be edited and goes to FL Studio
		l.missing++
		s.files, s.ch, s.frames = nil, len(cs), 1<<40
		key += fmt.Sprint("missing ", c.Stretch, " ", c.Pitch)
		if i, ok := l.bySrc[key]; ok {
			pc.Src = i
			return append(out, pc)
		}
		l.p.srcs = append(l.p.srcs, s)
		l.p.view.Sources = append(l.p.view.Sources, PlayerSource{Key: key, Frames: s.frames, Ch: s.ch, Missing: true})
		pc.Src = len(l.p.srcs) - 1
		l.bySrc[key] = pc.Src
		return append(out, pc)
	}
	s.ch, s.frames = min(2, s.files[0].Channels), s.files[0].Frames
	if len(s.files) == 2 {
		s.ch, s.frames = 2, min(s.frames, s.files[1].Frames)
	}
	if s.rendered() {
		key += fmt.Sprint(c.SrcOffset, " ", c.Length, " ", c.Stretch, " ", c.Pitch)
		pc.Off = 0
	}
	if i, ok := l.bySrc[key]; ok {
		pc.Src = i
		return append(out, pc)
	}
	if s.rendered() {
		s.base, s.frames = c.SrcOffset, c.Length
		buf := make([]float32, int(c.Length)*s.ch)
		s.amp = 1
		for q, x := range cs {
			snd := l.sound(s.files[q].Path)
			if snd == nil {
				continue
			}
			x.Gain = nil // the gain is applied when playing
			d := stretchedClip(s.files[q].Path, snd, x, l.sound)
			for i := 0; i < min(int(c.Length), len(d)/snd.Channels); i++ {
				for k := 0; k < s.ch; k++ {
					v := d[i*snd.Channels+min(k, snd.Channels-1)]
					if len(cs) == 2 {
						if k != q {
							continue
						}
						v = d[i*snd.Channels]
					}
					buf[i*s.ch+k] = v
					s.amp = math.Max(s.amp, math.Abs(float64(v)))
				}
			}
		}
		s.mem = make([]int16, len(buf))
		for i, v := range buf {
			s.mem[i] = int16(math.Round(float64(v) / s.amp * 32767))
		}
	}
	l.p.srcs = append(l.p.srcs, s)
	l.p.view.Sources = append(l.p.view.Sources, PlayerSource{Key: key, Frames: s.frames, Ch: s.ch, Base: s.base, Stretch: c.Stretch})
	pc.Src = len(l.p.srcs) - 1
	l.bySrc[key] = pc.Src
	return append(out, pc)
}

func (s *source) rendered() bool { return s.stretch > 0 || s.pitch != 0 }

// filePos is the place in the audio file of a position in the source.
func (s *source) filePos(off int64) int64 {
	if s.stretch > 0 {
		off = int64(math.Round(float64(off) / s.stretch))
	}
	return s.base + off
}

// read decodes n frames from at, interleaved by s.ch.
func (s *source) read(at int64, n int) []float32 {
	n = int(min(int64(n), s.frames-at))
	if n <= 0 || at < 0 {
		return nil
	}
	out := make([]float32, n*s.ch)
	if s.mem != nil {
		for i := range out {
			out[i] = float32(float64(s.mem[int(at)*s.ch+i]) * s.amp / 32767)
		}
		return out
	}
	for q, f := range s.files {
		d, err := f.Read(at, n)
		if err != nil {
			continue
		}
		for i := 0; i < len(d)/f.Channels; i++ {
			if len(s.files) == 2 {
				out[i*2+q] = d[i*f.Channels]
				continue
			}
			for k := 0; k < s.ch; k++ {
				out[i*s.ch+k] = d[i*f.Channels+k]
			}
		}
	}
	return out
}

func (s *source) peaks() []string {
	if s.lost {
		return nil
	}
	pk := make([][]byte, s.ch)
	for q := range pk {
		pk[q] = make([]byte, (s.frames+peakStep-1)/peakStep)
	}
	const step = peakStep * 256
	for at := int64(0); at < s.frames; at += step {
		d := s.read(at, step)
		for i, v := range d {
			if v < 0 {
				v = -v
			}
			// square root: quiet passages still show
			b := byte(math.Min(255, math.Sqrt(float64(v))*255))
			k := (int(at) + i/s.ch) / peakStep
			if b > pk[i%s.ch][k] {
				pk[i%s.ch][k] = b
			}
		}
	}
	out := make([]string, s.ch)
	for q := range pk {
		out[q] = base64.StdEncoding.EncodeToString(pk[q])
	}
	return out
}

// View is the timeline, as the session has it.
func (p *Player) View() PlayerView { return p.view }

// Set changes a track's mute, solo, volume (dB, added to the session's) and pan.
func (p *Player) Set(track int, mute, solo bool, vol, pan float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if track >= 0 && track < len(p.tracks) {
		t := p.tracks[track]
		t.mute, t.solo, t.vol, t.pan = mute, solo, vol, pan
	}
}

// SetBus changes the mute and volume (dB, added to the session's) of a mixer track that has no
// clips: every track that goes through it follows.
func (p *Player) SetBus(i int, mute bool, vol float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i >= 0 && i < len(p.bus) {
		p.bus[i].mute, p.bus[i].vol = mute, vol
	}
}

// after is what the buses after a track change: their volumes, and whether one is muted.
func (p *Player) after(t *ptrack) (vol float64, muted bool) {
	for _, i := range t.route {
		vol += p.bus[i].vol
		muted = muted || p.bus[i].mute
	}
	return vol, muted
}

// SetClips replaces the clips of a track.
func (p *Player) SetClips(track int, clips []PlayerClip) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if track < 0 || track >= len(p.tracks) {
		return
	}
	ok := make([]PlayerClip, 0, len(clips))
	for _, c := range clips {
		if c.Src >= 0 && c.Src < len(p.srcs) && c.Env < len(p.envs) && c.Len > 0 {
			ok = append(ok, c)
		}
	}
	p.tracks[track].clips = ok
	p.end = p.view.Length
	for _, t := range p.tracks {
		for _, c := range t.clips {
			p.end = max(p.end, c.Start+c.Len+int64(p.rate))
		}
	}
}

// PlayerChunk is a piece of the mix.
type PlayerChunk struct {
	Data   string // 16-bit stereo, base64
	Levels string // base64: for each track, levelSteps peaks (0-255, square root)
}

const levelSteps = 4

// soft bends what goes over 0.9 of full scale instead of cutting it off: raising a fader does not crackle.
func soft(v float64) float64 {
	const knee = .9
	if a := math.Abs(v); a > knee {
		return math.Copysign(knee+(1-knee)*math.Tanh((a-knee)/(1-knee)), v)
	}
	return v
}

// Chunk is n frames of the mix from pos: what the page plays.
func (p *Player) Chunk(pos int64, n int) PlayerChunk {
	if n <= 0 || n > 1<<18 {
		return PlayerChunk{}
	}
	p.mu.Lock()
	lv := make([]float32, len(p.tracks)*levelSteps)
	f := p.mix(pos, n, lv)
	p.mu.Unlock()
	b := make([]byte, 4*n)
	for i, v := range f {
		x := int16(math.Max(-32768, math.Min(32767, math.Round(soft(float64(v)*p.master)*32767))))
		b[2*i], b[2*i+1] = byte(x), byte(uint16(x)>>8)
	}
	l := make([]byte, len(lv))
	for i, v := range lv {
		l[i] = byte(math.Min(255, math.Sqrt(float64(v))*255))
	}
	return PlayerChunk{base64.StdEncoding.EncodeToString(b), base64.StdEncoding.EncodeToString(l)}
}

// block gives a decoded part of a source, kept for the next time.
func (p *Player) block(s *source, n int64) []float32 {
	p.tick++
	k := blockKey{s, n}
	if b := p.blocks[k]; b != nil {
		b.used = p.tick
		return b.data
	}
	if len(p.blocks) >= maxBlocks {
		var old blockKey
		at := int64(math.MaxInt64)
		for k, b := range p.blocks {
			if b.used < at {
				old, at = k, b.used
			}
		}
		delete(p.blocks, old)
	}
	b := &block{s.read(n*blockLen, blockLen), p.tick}
	p.blocks[k] = b
	return b.data
}

// mix adds the tracks between pos and pos+n into stereo floats. levels, when given, gets the
// peaks of each track.
func (p *Player) mix(pos int64, n int, levels []float32) []float32 {
	out := make([]float32, 2*n)
	solo := false
	for _, t := range p.tracks {
		solo = solo || t.solo
	}
	for ti, t := range p.tracks {
		if p.only != nil && !p.only[ti] || p.only == nil && (t.mute || (solo && !t.solo)) {
			continue
		}
		busVol, off := p.after(t)
		if off {
			continue
		}
		for i := range t.clips {
			c := &t.clips[i]
			if c.Muted || p.srcs[c.Src].lost || c.Start >= pos+int64(n) || c.Start+c.Len <= pos {
				continue
			}
			p.mixClip(out, pos, n, t, c, busVol, levels, ti)
		}
	}
	return out
}

func (p *Player) mixClip(out []float32, pos int64, n int, t *ptrack, c *PlayerClip, busVol float64, levels []float32, ti int) {
	const blk = 32
	s := p.srcs[c.Src]
	// only where the source has sound
	a := max(pos, c.Start, c.Start-c.Off)
	b := min(pos+int64(n), c.Start+c.Len, c.Start-c.Off+s.frames)
	fade := ptx.AudioClip{Length: c.Len, FadeIn: c.In, FadeOut: c.Out}
	for x := a; x < b; {
		off := x - c.Start + c.Off
		bn := off / blockLen
		data := p.block(s, bn)
		in := int(off - bn*blockLen)
		e := min(x+blk, b, x+int64(blockLen-in))
		if h := p.hole; h.to > h.from && h.track == ti {
			if x >= h.from && x < h.to {
				x = min(b, h.to)
				continue
			}
			if x < h.from {
				e = min(e, h.from)
			}
		}
		if (in+int(e-x))*s.ch > len(data) { // the file could not be read
			x = e
			continue
		}
		db := t.static + t.vol + busVol + c.Gain
		if t.curve != nil {
			db += t.curve.At(x)
		}
		if c.Env >= 0 {
			db += p.envs[c.Env].At(s.filePos(off))
		}
		if db <= -143 {
			x = e
			continue
		}
		g := math.Pow(10, db/20)
		rel := x - c.Start
		fading := rel < c.In || rel+blk >= c.Len-c.Out
		for q := 0; q < s.ch; q++ {
			var pn float64
			switch {
			case t.pans != nil && (s.ch == 2 || c.Side >= 0):
				pn = linear(t.pans[min(max(q, c.Side), len(t.pans)-1)], x)
			case s.ch == 2:
				pn = []float64{-100, 100}[q]
			case c.Side >= 0:
				pn = []float64{-100, 100}[c.Side]
			case t.pans != nil:
				pn = linear(t.pans[0], x)
			default:
				pn = t.pan
			}
			gl, gr := panGains(pn)
			fl, fr := float32(g*gl), float32(g*gr)
			var pk float32
			for y := x; y < e; y++ {
				v := data[(in+int(y-x))*s.ch+q]
				if fading {
					v *= float32(fadeGain(fade, y-c.Start))
				}
				out[2*(y-pos)] += v * fl
				out[2*(y-pos)+1] += v * fr
				if v < 0 {
					v = -v
				}
				pk = max(pk, v)
			}
			if levels != nil {
				k := ti*levelSteps + int((x-pos)*levelSteps/int64(n))
				levels[k] = max(levels[k], pk*float32(g))
			}
		}
		x = e
	}
}

// Bounce writes the mix as it plays now (edits, mute, solo, volumes, takes) to a 24-bit stereo
// WAV, between two positions (0, 0: everything).
func (p *Player) Bounce(out string, from, to int64, progress func(float64)) error {
	if progress == nil {
		progress = func(float64) {}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if to <= from {
		from, to = 0, p.end
	}
	mix := make([]float32, 0, 2*int(to-from))
	var peak float64
	const chunk = 1 << 16
	for pos := from; pos < to; pos += chunk {
		progress(float64(pos-from) / float64(to-from))
		f := p.mix(pos, int(min(chunk, to-pos)), nil)
		for _, v := range f {
			peak = math.Max(peak, math.Abs(float64(v)))
		}
		mix = append(mix, f...)
	}
	g := p.master
	if lim := math.Pow(10, -1.0/20); peak*g > lim { // what was unmuted may be louder
		g = lim / peak
	}
	for i := range mix {
		mix[i] *= float32(g)
	}
	defer progress(1)
	return saveMix(out, p.rate, mix)
}

// ApplyTo puts the edits into a session read again from its file, so that it converts to FL
// Studio as it is in the player: clips, and the volumes, pans and mutes that were changed.
func (p *Player) ApplyTo(au *ptx.PTXAudio) {
	p.mu.Lock()
	defer p.mu.Unlock()
	solo := false
	for _, t := range p.tracks {
		solo = solo || t.solo
	}
	var lines []ptx.AudioLine
	for _, t := range p.tracks {
		mute := t.mute || solo && !t.solo
		if !t.take || !mute {
			lines = append(lines, p.lines(t)...)
		}
		if au.Mixer == nil {
			continue
		}
		for i := range au.Mixer.Tracks {
			m := &au.Mixer.Tracks[i]
			if t.take || m.Name != t.name || len(m.Outputs) == 0 {
				continue
			}
			o := &m.Outputs[0]
			if mute != t.mute0 {
				o.Muted = mute
			}
			if t.pan != t.pan0 {
				o.Pan = t.pan / 100
			}
			if t.vol != 0 {
				o.DB += t.vol
				m.Volume = shift(m.Volume, t.vol)
			}
			break
		}
	}
	if au.Mixer != nil && len(au.Mixer.Tracks) == len(p.bus) {
		own := map[int]bool{}
		for _, t := range p.tracks {
			own[t.mix] = true
		}
		for i, b := range p.bus {
			m := &au.Mixer.Tracks[i]
			if own[i] || len(m.Outputs) == 0 {
				continue
			}
			if b.mute != b.mute0 {
				m.Outputs[0].Muted = b.mute
			}
			if b.vol != 0 {
				m.Outputs[0].DB += b.vol
				m.Volume = shift(m.Volume, b.vol)
			}
		}
	}
	for _, l := range au.Lines {
		if l.Inactive {
			lines = append(lines, l)
		}
	}
	au.Lines = lines
	if au.KeepEmpty && au.Mixer != nil { // a project of FLPTX: its empty tracks are not sent anywhere
		full := map[string]bool{}
		for _, l := range au.Lines {
			full[l.Name] = full[l.Name] || len(l.Clips) > 0
		}
		au.Lines = slices.DeleteFunc(au.Lines, func(l ptx.AudioLine) bool { return !full[l.Name] })
		au.Mixer.Tracks = slices.DeleteFunc(au.Mixer.Tracks, func(m ptx.MixTrack) bool { return !full[m.Name] })
	}
}

func shift(e ptx.Envelope, db float64) ptx.Envelope {
	if e == nil {
		return nil
	}
	n := append(ptx.Envelope(nil), e...)
	for i := range n {
		n[i].DB += db
	}
	return n
}

// lines writes a track's clips as the session's mono lines.
func (p *Player) lines(t *ptrack) []ptx.AudioLine {
	two := t.two
	for _, c := range t.clips {
		two = two || c.Side >= 0 || len(p.srcs[c.Src].names) == 2
	}
	out := []ptx.AudioLine{{Name: t.name}}
	if two {
		out = append(out, ptx.AudioLine{Name: t.name, Channel: 1})
	}
	for _, c := range t.clips {
		s := p.srcs[c.Src]
		a := ptx.AudioClip{RegionName: c.Name, Start: c.Start, Length: c.Len, SrcOffset: s.filePos(c.Off), Muted: c.Muted,
			FadeIn: c.In, FadeOut: c.Out, Stretch: s.stretch, Pitch: s.pitch}
		db := c.Gain
		for q := range out {
			if c.Side >= 0 && c.Side != q {
				continue
			}
			x := a
			x.File = s.names[min(q, len(s.names)-1)]
			g := db
			if two && c.Side < 0 && s.ch == 1 {
				g -= 3.0103 // a mono clip on both sides: as loud as in the centre
			}
			if c.Env >= 0 {
				x.Gain = shift(p.envs[c.Env], g)
			} else if g != 0 {
				x.Gain = ptx.Envelope{{At: 0, DB: g}}
			}
			out[q].Clips = append(out[q].Clips, x)
		}
	}
	return out
}
