package flp

// Builds an FLP that contains the tempo (+ automation) and audio clips placed on
// playlist lines. Audio-clip structures are copied from a project saved by FL Studio
// 26.1.6 (audio_base.flp); only the clip positions, sources, names and pan are patched.

import (
	"github.com/alengaa/ptx-to-flp/internal/ptx"

	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
)

//go:embed assets/audio_base.flp
var flpAudioBase []byte

type flEv struct {
	id   byte
	data []byte
}

// parseFLEvents splits an FLP into its 22-byte header and its events.
// Event 172 carries a 3-byte value in FL 26 (verified by the stream ending exactly at EOF).
func parseFLEvents(b []byte) ([]byte, []flEv, error) {
	if len(b) < 22 || string(b[:4]) != "FLhd" || string(b[14:18]) != "FLdt" {
		return nil, nil, errors.New("not an FLP")
	}
	var evs []flEv
	pos := 22
	for pos < len(b) {
		id := b[pos]
		pos++
		var n int
		switch {
		case id < 64:
			n = 1
		case id < 128:
			n = 2
		case id < 192:
			n = 4
		default:
			shift := 0
			for {
				if pos >= len(b) {
					return nil, nil, errors.New("truncated FLP")
				}
				c := int(b[pos])
				pos++
				n |= (c & 0x7f) << shift
				shift += 7
				if c&0x80 == 0 {
					break
				}
			}
		}
		if id == 172 {
			n = 3
		}
		if pos+n > len(b) {
			return nil, nil, errors.New("truncated FLP")
		}
		evs = append(evs, flEv{id, b[pos : pos+n]})
		pos += n
	}
	return b[:22], evs, nil
}

func serializeFL(head []byte, evs []flEv) []byte {
	out := append([]byte{}, head...)
	for _, e := range evs {
		out = append(out, e.id)
		if e.id >= 192 {
			out = append(out, varLen(len(e.data))...)
		}
		out = append(out, e.data...)
	}
	binary.LittleEndian.PutUint32(out[18:], uint32(len(out)-22))
	return out
}

func utf16z(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 0, len(u)*2+2)
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return append(b, 0, 0)
}

func indexOfID(evs []flEv, id byte, from int) int {
	for i := from; i < len(evs); i++ {
		if evs[i].id == id {
			return i
		}
	}
	return -1
}

// ---- tempo map: seconds <-> beats ------------------------------------------------

type tempoMap struct {
	beat, bpm, time []float64 // segment start (beats), tempo, cumulative seconds at start
}

func newTempoMap(ev []ptx.TempoEvent) tempoMap {
	var m tempoMap
	add := func(b, bpm float64) {
		t := 0.0
		if n := len(m.beat); n > 0 {
			t = m.time[n-1] + (b-m.beat[n-1])*60/m.bpm[n-1]
		}
		m.beat = append(m.beat, b)
		m.bpm = append(m.bpm, bpm)
		m.time = append(m.time, t)
	}
	if len(ev) == 0 || ev[0].Ticks != 0 {
		bpm := 120.0
		if len(ev) > 0 {
			bpm = ev[0].BPM
		}
		add(0, bpm)
	}
	for _, e := range ev {
		if n := len(m.beat); n > 0 && e.Beats() <= m.beat[n-1] {
			m.bpm[n-1] = e.BPM // same position: later event wins
			continue
		}
		add(e.Beats(), e.BPM)
	}
	return m
}

func (m tempoMap) timeAtBeat(b float64) float64 {
	i := sort.Search(len(m.beat), func(i int) bool { return m.beat[i] > b }) - 1
	if i < 0 {
		i = 0
	}
	return m.time[i] + (b-m.beat[i])*60/m.bpm[i]
}

func (m tempoMap) beatAtTime(t float64) float64 {
	i := sort.Search(len(m.time), func(i int) bool { return m.time[i] > t }) - 1
	if i < 0 {
		i = 0
	}
	return m.beat[i] + (t-m.time[i])*m.bpm[i]/60
}

// ---- pan ------------------------------------------------------------------------

const (
	panLeft   = 0
	panCenter = 6400
	panRight  = 12800
)

var sideRe = regexp.MustCompile(`(?i)(?:^|[\s._\-(\[])([lr])[)\]]?$`)

// lineSides decides hard-pan sides for the selected lines: two consecutive lines with
// the same track label are a split-stereo pair (first = left); otherwise a trailing
// L / R in the name decides; anything else stays centered.
func lineSides(lines []ptx.AudioLine) []int {
	sides := make([]int, len(lines))
	for i := range sides {
		sides[i] = panCenter
	}
	for i := 0; i < len(lines); i++ {
		if i+1 < len(lines) && lines[i].Name == lines[i+1].Name {
			sides[i], sides[i+1] = panLeft, panRight
			i++
			continue
		}
		if m := sideRe.FindStringSubmatch(lines[i].Name); m != nil {
			if strings.EqualFold(m[1], "l") {
				sides[i] = panLeft
			} else {
				sides[i] = panRight
			}
		}
	}
	return sides
}

// mergeStereoFiles joins the two lines of a stereo track that plays interleaved stereo files.
// Each FL channel already plays both sides, so placing the file twice would add everything
// the sides share (the bass above all) to itself. Split .L / .R files stay on two lines.
func mergeStereoFiles(lines []ptx.AudioLine) []ptx.AudioLine {
	var out []ptx.AudioLine
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		if i+1 >= len(lines) || lines[i].Name != lines[i+1].Name || len(lines[i].Clips) != len(lines[i+1].Clips) {
			continue
		}
		same := len(lines[i].Clips) > 0
		for k, c := range lines[i].Clips {
			o := lines[i+1].Clips[k]
			if c.File != o.File || c.Start != o.Start || c.Length != o.Length || c.SrcOffset != o.SrcOffset {
				same = false
			}
		}
		if same {
			i++
		}
	}
	return out
}

func delayMono(lines []ptx.AudioLine, n int64) []ptx.AudioLine {
	out := append([]ptx.AudioLine{}, lines...)
	for i, l := range out {
		stereo := i > 0 && lines[i-1].Name == l.Name || i+1 < len(lines) && lines[i+1].Name == l.Name
		if stereo || sideRe.MatchString(l.Name) {
			continue
		}
		c := append([]ptx.AudioClip{}, l.Clips...)
		for k := range c {
			c[k].Start += n
		}
		out[i].Clips = c
	}
	return out
}

// ---- builder -------------------------------------------------------------------

// BuildOptions controls BuildFLPFull.
type BuildOptions struct {
	Events   []ptx.TempoEvent // tempo events as read from the PTX (not shifted)
	StartBar int              // song starts at this bar (1 = session start)
	Audio    *ptx.PTXAudio    // nil = no audio
	Lines    int              // lines with content to use: >0 first N, 0 = all, <0 none
	AudioDir string           // folder holding the session's audio files
	// PathFor, if set, can replace the sample path written for the clip on line index li.
	PathFor func(li int, found string) string
	// RenderDir, if set, is where copies of clips with clip gain or fader automation are written
	// with that volume applied (see renderer).
	RenderDir string
	// NoColors leaves tracks, channels and mixer tracks in FL's default colour, ungrouped.
	NoColors bool
	// NameOnly writes bare file names: the audio sits next to the .flp.
	NameOnly bool
	// OnFile is called with every original audio file a clip uses (not the volume copies).
	OnFile func(path string)
	// Progress is called as clips are placed (done of total).
	Progress func(done, total int)
	// RecoverTakes also places the session's unplaced regions (see ptx.PTXAudio.Unplaced) on
	// extra lines below the regular audio, at their stored positions. Best guess only.
	RecoverTakes bool
	// AddDiskTakes also places audio files found on disk that the session does not register
	// (ptx.PTXAudio.DiskTakes), at their recording timestamp.
	AddDiskTakes bool
	// FL26 keeps the FL Studio 26 layout. The default is one FL Studio 20.8, 21 and later open.
	FL26 bool
	// FL208 writes the FL Studio 20.8 layout, which has no clip fades, instead of FL Studio 21's.
	FL208 bool
	// NoMixer leaves FL's mixer empty instead of rebuilding the session's.
	NoMixer bool
	// Plugins chooses between the session's own plug-ins and FL's effects.
	Plugins PluginMode
	// NoPlaceholders leaves out the plug-ins FL cannot load, instead of a bypassed slot with their name.
	NoPlaceholders bool
	// ClipsOnly gives every track its own named mixer track, without effects, volumes or sends.
	ClipsOnly bool
	// UsedOnly drops playlists that are on no track of the session (old takes).
	UsedOnly bool
	// VoiceDelayMS moves the clips of mono tracks (the voices) later. Sessions mixed without delay
	// compensation play them late by the latency of their plug-ins; the .ptx does not say so.
	VoiceDelayMS float64
}

// flItemMuted is the playlist item flag FL Studio sets on a muted clip (seen as 0x2040).
const flItemMuted = 0x2000

type plItem struct {
	tick       uint32
	ch         int
	lenTicks   uint32
	lane       int
	startMS    float32
	endMS      float32
	isAutoClip bool
	muted      bool
	fadeIn     float32 // ms
	fadeOut    float32
}

// BuildFLPFull creates the project and returns it with a human-readable report.
func BuildFLPFull(o BuildOptions) ([]byte, string, error) {
	if len(o.Events) == 0 {
		return nil, "", errors.New("no tempo information")
	}
	if o.StartBar < 1 {
		o.StartBar = 1
	}
	shifted := ShiftToStart(o.Events, o.StartBar)
	distinct := false
	for _, e := range shifted {
		if e.BPM != shifted[0].BPM {
			distinct = true
		}
	}
	bpm, _ := ClampFLTempo(shifted[0].BPM)

	if o.Audio == nil {
		if distinct {
			b, _, err := BuildFLPWithAutomation(shifted)
			return b, "", err
		}
		return BuildFLP(bpm), "", nil
	}

	// choose the base project
	var base []byte
	if distinct {
		b, _, err := BuildFLPWithAutomation(shifted)
		if err != nil {
			return nil, "", err
		}
		base = b
	} else {
		base = append([]byte{}, flpAudioBase...)
	}
	head, evs, err := parseFLEvents(base)
	if err != nil {
		return nil, "", err
	}
	_, aevs, err := parseFLEvents(flpAudioBase)
	if err != nil {
		return nil, "", err
	}

	// the reference's first audio channel record (events 64 .. before the next 64)
	c0 := indexOfID(aevs, 64, 0)
	c1 := indexOfID(aevs, 64, c0+1)
	c2 := indexOfID(aevs, 64, c1+1)
	if c0 < 0 || c1 < 0 || c2 < 0 {
		return nil, "", errors.New("internal template is damaged")
	}
	chanTpl := aevs[c1:c2]
	// the reference's first playlist item (an untouched audio clip)
	pl := aevs[indexOfID(aevs, 233, 0)].data
	if len(pl) < 88 {
		return nil, "", errors.New("internal template is damaged")
	}
	audioItem := append([]byte{}, pl[:88]...)

	// where do channel records go, and what do we drop?
	first64 := indexOfID(evs, 64, 0)
	end99 := indexOfID(evs, 99, first64)
	if first64 < 0 || end99 < 0 {
		return nil, "", errors.New("internal template is damaged")
	}
	insertAt := end99
	if !distinct { // audio-only base: keep its Sampler channel, drop its 2 sample channels
		second64 := indexOfID(evs, 64, first64+1)
		if second64 < 0 {
			return nil, "", errors.New("internal template is damaged")
		}
		evs = append(evs[:second64:second64], evs[end99:]...)
		insertAt = second64
	}

	// select lines
	lines := o.Audio.Lines
	dropped := 0
	if o.UsedOnly {
		lines = nil
		for _, l := range o.Audio.Lines {
			if l.Inactive {
				dropped++
				continue
			}
			lines = append(lines, l)
		}
	}
	if o.Lines < 0 { // takes only
		lines = nil
	} else if o.Lines > 0 && o.Lines < len(lines) {
		lines = lines[:o.Lines]
	}
	if o.VoiceDelayMS != 0 {
		lines = delayMono(lines, int64(math.Round(o.VoiceDelayMS/1000*float64(o.Audio.SampleRate))))
	}
	stereoName := map[string]bool{} // before the pairs of interleaved files become one line
	for i := 0; i+1 < len(lines); i++ {
		if lines[i].Name == lines[i+1].Name {
			stereoName[lines[i].Name] = true
		}
	}
	lines = mergeStereoFiles(lines)
	mix := o.Audio.Mixer
	var sendRep []string
	if o.RenderDir != "" && !o.ClipsOnly && !o.NoMixer && !o.FL26 {
		mix, lines, sendRep = splitAutomatedSends(mix, lines, o.Audio.SampleRate)
	}
	sendCopy := map[string]bool{} // their clips only make sense with the send's level baked in
	if mix != o.Audio.Mixer && mix != nil {
		for _, t := range mix.Tracks[len(o.Audio.Mixer.Tracks):] {
			sendCopy[t.Name] = true
		}
	}
	nRegular := len(lines)
	var extra []ptx.AudioClip
	if o.RecoverTakes {
		extra = append(extra, o.Audio.Unplaced...)
	}
	if o.AddDiskTakes {
		extra = append(extra, o.Audio.DiskTakes...)
	}
	if len(extra) > 0 {
		sort.SliceStable(extra, func(a, b int) bool { return extra[a].Start < extra[b].Start })
		for i, lane := range ptx.PackLanes(extra) {
			lines = append(lines, ptx.AudioLine{Name: fmt.Sprintf("Recovered takes %d", i+1), Clips: lane})
		}
	}
	sides := lineSides(lines)
	kind := make([]int, len(lines))
	for i, l := range lines {
		kind[i] = trackKind(l.Name, stereoName[l.Name] || sides[i] != panCenter, i >= nRegular)
	}
	var inserts []flInsert
	lineIns := make([]int, len(lines))
	mixRep := ""
	if !o.FL26 && !o.NoMixer {
		if o.ClipsOnly {
			inserts, lineIns, mixRep = plainMixer(lines)
		} else {
			inserts, lineIns, mixRep = planMixer(mix, lines, bpm, mixOpts{Mode: o.Plugins, NoPlaceholders: o.NoPlaceholders})
		}
	}
	sr := float64(o.Audio.SampleRate)
	origMap := newTempoMap(o.Events)
	t0 := origMap.timeAtBeat(float64(o.StartBar-1) * 4)
	newMap := newTempoMap(shifted)

	var report strings.Builder
	type chanKey struct {
		path string
		pan  int
		ins  int // a sound used on two tracks needs a channel for each
	}
	chanID := map[chanKey]int{}
	chanKind := map[chanKey]int{}
	var chanOrder []chanKey
	var items []plItem
	skippedEarly, noFile, missing := 0, 0, 0
	firstClipSec := math.Inf(1)

	linePan := make([][]ptx.Envelope, len(lines)) // pan automation of each line's track
	if mix != nil && !o.ClipsOnly && !o.NoMixer && !o.FL26 {
		pt := map[string][]ptx.Envelope{}
		for _, t := range mix.Tracks {
			if _, ok := pt[t.Name]; !ok && len(t.Outputs) > 0 {
				pt[t.Name] = t.Outputs[0].PanAuto
			}
		}
		for li, l := range lines {
			pa := pt[l.Name]
			switch {
			case pa == nil:
			case sides[li] == panLeft:
				linePan[li] = pa[:1]
			case sides[li] == panRight:
				linePan[li] = pa[len(pa)-1:]
			default:
				linePan[li] = pa
			}
		}
	}
	var rd *renderer
	var faders []ptx.Envelope
	if o.RenderDir != "" {
		rd = newRenderer(o.RenderDir)
		if !o.ClipsOnly && !o.NoMixer && !o.FL26 {
			faders = faderEnvelopes(mix, lines)
		}
	}
	total, done := 0, 0
	for _, l := range lines {
		total += len(l.Clips)
	}
	for li, line := range lines {
		lane := li + 1
		for _, c := range line.Clips {
			done++
			if o.Progress != nil {
				o.Progress(done, total)
			}
			if c.File == "" {
				noFile++
				continue
			}
			path := ptx.FindAudioFile(o.AudioDir, c.File)
			if path == "" {
				missing++
				path = filepath.Join(o.AudioDir, strings.TrimSpace(filepath.Base(strings.ReplaceAll(c.File, "\\", "/"))))
			}
			srcBase := c.SrcOffset
			rendered := false
			if rd != nil {
				var f ptx.Envelope
				if faders != nil {
					f = faders[li]
				}
				if p, ok := rd.clipPan(path, c, f, linePan[li]); ok {
					path, srcBase, rendered = p, 0, true
				}
			}
			if o.OnFile != nil && !rendered {
				o.OnFile(path)
			}
			if o.PathFor != nil && !rendered {
				path = o.PathFor(li, path)
			}
			if o.NameOnly {
				path = filepath.Base(path)
			}
			side := sides[li]
			if rendered && linePan[li] != nil {
				side = panCenter // the pan is in the sound
			}
			key := chanKey{path, side, lineIns[li]}
			id, ok := chanID[key]
			if !ok {
				id = len(chanOrder) + 1
				chanID[key] = id
				chanOrder = append(chanOrder, key)
				chanKind[key] = kind[li]
			}
			tStart := float64(c.Start)/sr - t0
			tEnd := float64(c.Start+c.Length)/sr - t0
			if tEnd <= 0 {
				skippedEarly++
				continue
			}
			src := float64(srcBase)
			if tStart < 0 { // starts before the song: trim the start
				src += -tStart * sr
				tStart = 0
			}
			tick := math.Ceil(newMap.beatAtTime(tStart)*flPPQ - 1e-6)
			tc := newMap.timeAtBeat(tick / flPPQ)
			if d := tc - tStart; d > 0 { // placed up to one tick late: absorb it in the source offset
				src += d * sr
			}
			endTick := math.Round(newMap.beatAtTime(tEnd) * flPPQ)
			if endTick <= tick {
				endTick = tick + 1
			}
			firstClipSec = math.Min(firstClipSec, tStart)
			items = append(items, plItem{
				tick: uint32(tick), ch: id, lenTicks: uint32(endTick - tick), lane: lane,
				startMS: float32(src / sr * 1000),
				endMS:   float32(float64(srcBase+c.Length) / sr * 1000),
				fadeIn:  float32(float64(c.FadeIn) / sr * 1000),
				fadeOut: float32(float64(c.FadeOut) / sr * 1000),
				// recovered takes, playlists on no track, clips muted in Pro Tools, and copies
				// for an automated send that could not be given its level
				muted: li >= nRegular || line.Inactive || c.Muted || (sendCopy[line.Name] && !rendered),
			})
		}
		fmt.Fprintf(&report, "  track %d: %s (%d clips)\n", lane, line.Name, len(line.Clips))
	}

	// channel records, each in the display group of its kind
	groupBase, lastGroup := 0, -1
	for i, e := range evs[:insertAt] {
		if e.id == 231 {
			groupBase, lastGroup = groupBase+1, i
		}
	}
	groupOf := map[int]int{}
	var groupEvs []flEv
	for _, key := range chanOrder {
		if _, ok := groupOf[chanKind[key]]; !ok {
			groupOf[chanKind[key]] = groupBase + len(groupEvs)
			groupEvs = append(groupEvs, flEv{231, utf16z(kinds[chanKind[key]].name)})
		}
	}
	if lastGroup < 0 || o.NoColors {
		groupEvs = nil
	}
	var chEvs []flEv
	for k, key := range chanOrder {
		stem := strings.TrimSuffix(filepath.Base(key.path), filepath.Ext(key.path))
		for _, e := range chanTpl {
			d := append([]byte{}, e.data...)
			switch e.id {
			case 64:
				binary.LittleEndian.PutUint16(d, uint16(k+1))
			case 212:
				binary.LittleEndian.PutUint32(d[40:], uint32(12+26*k))
				binary.LittleEndian.PutUint32(d[44:], uint32(96+26*k))
			case 203:
				d = utf16z(stem)
			case 196:
				d = utf16z(key.path)
			case 219:
				binary.LittleEndian.PutUint32(d, uint32(key.pan))
			case 128:
				if !o.NoColors {
					d = kindRGBA(chanKind[key])
				}
			case 145:
				if groupEvs != nil {
					d = i32s(groupOf[chanKind[key]])
				}
			}
			chEvs = append(chEvs, flEv{e.id, d})
		}
	}
	evs = append(evs[:insertAt:insertAt], append(chEvs, evs[insertAt:]...)...)
	if groupEvs != nil {
		evs = append(evs[:lastGroup+1:lastGroup+1], append(groupEvs, evs[lastGroup+1:]...)...)
	}

	// automation clip goes on the line below the audio
	autoLane := len(lines) + 1
	var plData []byte
	sort.SliceStable(items, func(a, b int) bool {
		if items[a].tick != items[b].tick {
			return items[a].tick < items[b].tick
		}
		return items[a].lane < items[b].lane
	})
	for i, it := range items {
		b := append([]byte{}, audioItem...)
		binary.LittleEndian.PutUint32(b[32:], uint32(i+1)) // clip id
		binary.LittleEndian.PutUint32(b[0:], it.tick)
		binary.LittleEndian.PutUint16(b[6:], uint16(it.ch))
		binary.LittleEndian.PutUint32(b[8:], it.lenTicks)
		binary.LittleEndian.PutUint16(b[12:], uint16(500-it.lane))
		binary.LittleEndian.PutUint32(b[24:], math.Float32bits(it.startMS))
		binary.LittleEndian.PutUint32(b[28:], math.Float32bits(it.endMS))
		binary.LittleEndian.PutUint32(b[36:], math.Float32bits(it.fadeIn))
		binary.LittleEndian.PutUint32(b[44:], math.Float32bits(it.fadeOut))
		if it.muted {
			binary.LittleEndian.PutUint16(b[18:], binary.LittleEndian.Uint16(b[18:])|flItemMuted)
		}
		plData = append(plData, b...)
	}
	pi := indexOfID(evs, 233, 0)
	if pi < 0 {
		return nil, "", errors.New("internal template is damaged")
	}
	if distinct { // keep the template's automation item (first 88 bytes), moved below the audio
		a := append([]byte{}, evs[pi].data[:88]...)
		binary.LittleEndian.PutUint16(a[12:], uint16(500-autoLane))
		plData = append(plData, a...)
	}
	evs[pi] = flEv{233, plData}

	// Pro Tools memory locations become playlist markers. FL Studio reads them after the playlist
	// and its tracks (added at the end, once the tracks are in their final layout).
	var marks []flEv
	var markNames []string
	for _, mk := range o.Audio.Markers {
		sec := origMap.timeAtBeat(float64(mk.Ticks)/ptx.TicksPerBeat) - t0
		if sec < -1e-6 {
			continue // before the chosen song start
		}
		tick := uint32(math.Round(newMap.beatAtTime(math.Max(sec, 0)) * flPPQ))
		marks = append(marks, flEv{148, i32s(int(tick))}, flEv{33, []byte{4}}, flEv{34, []byte{4}}, flEv{205, utf16z(mk.Name)})
		markNames = append(markNames, mk.Name)
	}

	// project tempo
	if ti := indexOfID(evs, 156, 0); ti >= 0 {
		binary.LittleEndian.PutUint32(evs[ti].data, uint32(math.Round(bpm*1000)))
	}

	if len(extra) > 0 {
		fmt.Fprintf(&report, "  %d unused takes added on %d extra tracks, muted (estimated positions)\n", len(extra), len(lines)-nRegular)
	}
	fmt.Fprintf(&report, "  %d audio clips on %d tracks, %d channels\n", len(items), len(lines), len(chanOrder))
	if len(markNames) > 0 {
		word := "markers"
		if len(markNames) == 1 {
			word = "marker"
		}
		fmt.Fprintf(&report, "  %d %s in the playlist: %s\n", len(markNames), word, strings.Join(markNames, ", "))
	}
	for _, f := range o.Audio.Stretched {
		how := ""
		if f.FileBPM > 0 {
			how = fmt.Sprintf(" (%s BPM in its name)", ptx.FormatBPM(f.FileBPM))
		}
		fmt.Fprintf(&report, "  Elastic Audio: %s%s plays at %.1f %% of its length in Pro Tools (%d clips)\n", f.File, how, f.Ratio*100, f.Clips)
	}
	if len(o.Audio.Stretched) > 0 && rd == nil {
		report.WriteString("  WARNING: those clips are NOT stretched in this project (no folder for stretched copies).\n")
	}
	pitched := map[string]float64{}
	for _, l := range lines {
		for _, c := range l.Clips {
			if c.Pitch != 0 {
				pitched[c.RegionName] = c.Pitch
			}
		}
	}
	for _, n := range sortedKeys(pitched) {
		fmt.Fprintf(&report, "  Elastic Audio: clip %s is pitched %+g semitones in Pro Tools\n", n, pitched[n])
	}
	if len(pitched) > 0 && rd == nil {
		report.WriteString("  WARNING: pitched clips are NOT pitched in this project (no folder for the copies).\n")
	}
	if rd != nil && rd.stretched > 0 {
		fmt.Fprintf(&report, "  %d stretched or pitched copies were made, so they sound like in Pro Tools\n", rd.stretched)
	}
	if rd != nil && rd.made > rd.stretched {
		fmt.Fprintf(&report, "  %d clips have clip gain or volume automation: copies with that volume were written to\n    %s\n", rd.made-rd.stretched, o.RenderDir)
	} else if rd != nil && rd.made > 0 {
		fmt.Fprintf(&report, "  Copies written to %s\n", o.RenderDir)
	}
	if rd != nil && len(rd.failed) > 0 {
		fmt.Fprintf(&report, "  %d clips keep their original volume (no copy could be made):\n", len(rd.failed))
		for i, f := range rd.failed {
			if i == 10 {
				fmt.Fprintf(&report, "    ... and %d more\n", len(rd.failed)-10)
				break
			}
			report.WriteString("    " + f + "\n")
		}
	}
	if skippedEarly > 0 {
		fmt.Fprintf(&report, "  %d clips end before the song start and were skipped\n", skippedEarly)
	}
	if noFile > 0 {
		fmt.Fprintf(&report, "  %d clips without a source file were skipped\n", noFile)
	}
	if missing > 0 {
		fmt.Fprintf(&report, "  WARNING: %d clips use audio files that are not in:\n    %s\n", missing, o.AudioDir)
	}
	if len(items) == 0 {
		return nil, report.String(), errors.New("no audio clips could be placed")
	}
	if o.Audio.GroupsMissing > 0 {
		fmt.Fprintf(&report, "  WARNING: %d clip groups could not be opened\n", o.Audio.GroupsMissing)
	}
	if !o.FL26 {
		var names []string
		for i, l := range lines {
			n := l.Name
			switch {
			case sides[i] == panLeft && !strings.HasSuffix(n, "L"):
				n += " L"
			case sides[i] == panRight && !strings.HasSuffix(n, "R"):
				n += " R"
			}
			names = append(names, n)
		}
		head, evs = toFL20(head, evs, names, o.FL208)
		// playlist tracks: colour, and each run of one kind grouped under its first track
		t := 0
		for i, e := range evs {
			if e.id != 238 {
				continue
			}
			if t < len(lines) && len(e.data) > 46 && !o.NoColors {
				d := append([]byte{}, e.data...)
				copy(d[4:8], kindRGBA(kind[t]))
				if t > 0 && kind[t] == kind[t-1] {
					d[46] = 1
				}
				evs[i].data = d
			}
			t++
		}
		for li, n := range lineIns {
			if !o.NoColors && n > 0 && n < len(inserts) && inserts[n].color == nil {
				inserts[n].color = kindRGBA(kind[li])
			}
		}
		ch := -1
		for i, e := range evs {
			if e.id == 64 {
				ch = int(binary.LittleEndian.Uint16(e.data))
			}
			if e.id == 22 && ch >= 1 && ch <= len(chanOrder) {
				evs[i].data = []byte{byte(chanOrder[ch-1].ins)}
			}
		}
		if inserts != nil {
			at := len(evs)
			for i := len(evs) - 1; i >= 0; i-- {
				if evs[i].id == 133 {
					at = i
					break
				}
			}
			evs = append(evs[:at:at], append(mixerEvents(inserts), evs[at:]...)...)
			report.WriteString(mixRep)
			for _, r := range sendRep {
				report.WriteString("  " + r + "\n")
			}
		}
		if dropped > 0 {
			fmt.Fprintf(&report, "  %d playlists of old takes left out\n", dropped)
		}
	}
	if len(marks) > 0 {
		at := indexOfID(evs, 233, 0)
		for at++; at < len(evs) && (evs[at].id == 238 || evs[at].id == 239 || evs[at].id == 43); at++ {
		}
		evs = append(evs[:at:at], append(marks, evs[at:]...)...)
	}
	return serializeFL(head, evs), report.String(), nil
}

func sortedKeys(m map[string]float64) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}
