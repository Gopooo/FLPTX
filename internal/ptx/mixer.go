package ptx

import (
	"bytes"
	"encoding/binary"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Plugin is one insert of a Pro Tools track.
type Plugin struct {
	Code   string // type code from the settings chunk, e.g. "FabFFQ2p", "VSTwUA.."
	Name   string // plug-in name when the settings carry one (Waves)
	Title  string // the name Pro Tools shows, from the session's plug-in list
	Active bool
	Params []float64 // Waves "RealWorld" values of the active setup (NaN for "*")
	Bands  []EQBand  // FabFilter Pro-Q 2 and 3
	// State holds the named controls of Avid's EQ3 and Dynamics III, and for D-Verb "mix",
	// "filter" and "decay" (0..1).
	State map[string]float64
	// Settings are the controls FLPTX can read with certainty, for people to see.
	Settings []Setting
	// JUCE is the plug-in's own saved state (the XML text of a JUCE plug-in such as Auto-Tune),
	// nil when the state is in another format.
	JUCE []byte
}

// EQBand is one Pro-Q 2 band. Shape: 0 bell, 1 low shelf, 2 low cut, 3 high shelf, 4 high cut.
type EQBand struct {
	Freq, Gain, Q float64
	Shape         int
}

// Output is a track output or send.
type Output struct {
	Bus    string
	Target int // index in Mixer.Tracks, -1 for a hardware output
	DB     float64
	Pan    float64 // -1..1
	mono   bool
	Muted  bool
	uid    string
	// Automation, by timeline sample; nil when it does not move. MuteAuto is 1 where the
	// output is muted and 0 where it plays (sends switched on for a few words: delay throws).
	// PanAuto has one curve per channel (two for a stereo track), from -100 (left) to 100.
	LevelAuto Envelope
	MuteAuto  Envelope
	PanAuto   []Envelope
}

// MixTrack is one channel strip. Outputs[0] is the main output, the rest are sends.
type MixTrack struct {
	Name    string
	Plugins []Plugin
	Outputs []Output
	// Volume is the fader automation, in dB, by timeline sample. Nil when the fader does not move.
	Volume Envelope
}

// Mixer is the session's mixer in track order.
type Mixer struct {
	Tracks  []MixTrack
	Centred int // mono tracks put back in the centre, see centreMono
}

var (
	wavesNameRe  = regexp.MustCompile(`<PluginName>(.*?)</PluginName>`)
	wavesParamRe = regexp.MustCompile(`(?s)<Parameters Type="RealWorld">(.*?)</Parameters>`)
	codeRe       = regexp.MustCompile(`[A-Za-z][ -~]{11}`)
)

func walk(bs []*pblock, f func(*pblock)) {
	for _, b := range bs {
		f(b)
		walk(b.kids, f)
	}
}

func rdI32(d []byte, p int) int { return int(int32(binary.LittleEndian.Uint32(d[p:]))) }

// extractMixer reads channel strips (0x261B): inserts (0x1038), outputs and sends (0x260D) with
// levels in tenths of a dB. A bus is identified by an 8-byte id, and the strip that has
// the bus as its input repeats that id after its last output.
func extractMixer(d []byte, top []*pblock, tick func(uint64) int64) *Mixer {
	names := map[string]string{}
	for _, b := range findByCT(top, 0x251A) {
		n, after := readPTString(d, b.off+4)
		if after+18 <= len(d) {
			names[string(d[after+10:after+18])] = n
		}
	}
	m := &Mixer{}
	input := map[string]int{}
	var ends []int
	var strips []*pblock
	for _, s := range findByCT(top, 0x261B) {
		t := MixTrack{}
		last := s.off
		for _, k := range s.kids {
			last = k.off + k.size
			switch k.ct {
			case 0x102D:
				for _, h := range findByCT(k.kids, 0x2619) {
					n, after := readPTString(d, h.off+2)
					t.Name = n
					if after+19 <= len(d) {
						if real, ok := names[string(d[after+11:after+19])]; ok && real != "" {
							t.Name = real
						}
					}
				}
			case 0x260D:
				if o, ok := readOutput(d, k); ok {
					// kids: 0x260A level (dB), 0x260A mute (0/1), 0x260C with a 0x260A pan per channel
					direct := 0
					var pans []Envelope
					panMoves := false
					for _, a := range k.kids {
						switch a.ct {
						case 0x260A:
							l := readAutoList(d, a.off+2)
							if !l.valid {
								direct++
								continue
							}
							switch direct {
							case 0: // In Read mode the automation is what plays, and the stored
								// fader value stops at +6 dB.
								o.DB = l.pts[0].DB
								if !l.pts.Flat(o.DB) {
									o.LevelAuto = timeline(l, 1, tick)
								}
							case 1:
								if !l.pts.Flat(l.pts[0].DB) {
									o.MuteAuto = timeline(l, 10, tick)
								}
							}
							direct++
						case 0x260C: // one per channel
							for _, q := range findByCT(a.kids, 0x260A) {
								if l := readAutoList(d, q.off+2); l.valid {
									pans = append(pans, timeline(l, 10, tick))
									panMoves = panMoves || !l.pts.Flat(l.pts[0].DB)
								}
							}
						}
					}
					if panMoves {
						o.PanAuto = pans
					}
					if len(t.Outputs) == 0 { // the main output's level is the fader
						t.Volume = o.LevelAuto
					}
					t.Outputs = append(t.Outputs, o)
				}
			default:
				walk([]*pblock{k}, func(b *pblock) {
					if b.ct == 0x1038 {
						if p, ok := readPlugin(d, b); ok {
							t.Plugins = append(t.Plugins, p)
						}
					}
				})
			}
		}
		m.Tracks = append(m.Tracks, t)
		strips = append(strips, s)
		ends = append(ends, last)
	}
	m.centreMono()
	receivers := func(uid string) []int {
		var r []int
		for i, s := range strips {
			if uid != "" && bytes.Contains(d[ends[i]:s.off+s.size], []byte(uid)) {
				r = append(r, i)
			}
		}
		return r
	}
	for _, t := range m.Tracks {
		for _, o := range t.Outputs {
			if _, ok := input[o.uid]; ok {
				continue
			}
			// Several strips can listen to one bus (a print track next to the real master):
			// follow one that is not muted, then one that goes to the hardware,
			// then the one with more active plug-ins.
			best, score := -1, -1
			for _, i := range receivers(o.uid) {
				n := 0
				for _, p := range m.Tracks[i].Plugins {
					if p.Active {
						n++
					}
				}
				if q := m.Tracks[i].Outputs; len(q) > 0 {
					if len(receivers(q[0].uid)) == 0 {
						n += 100
					}
					if q[0].Muted { // a muted copy of the bus is not what is heard
						n -= 1000
					}
				}
				if best < 0 || n > score {
					best, score = i, n
				}
			}
			input[o.uid] = best
		}
	}
	for i := range m.Tracks {
		for j := range m.Tracks[i].Outputs {
			o := &m.Tracks[i].Outputs[j]
			o.Target = -1
			if t, ok := input[o.uid]; ok && t != i {
				o.Target = t
			}
		}
	}
	return m
}

// centreMono puts mono tracks back in the centre when every one of them, three or more, is stored
// hard left. Nobody mixes that way: it is left over from how the session was prepared.
func (m *Mixer) centreMono() {
	var mono []*Output
	for i := range m.Tracks {
		if o := m.Tracks[i].Outputs; len(o) > 0 && o[0].mono {
			if o[0].Pan != -1 {
				return
			}
			mono = append(mono, &o[0])
		}
	}
	if len(mono) < 3 {
		return
	}
	for _, o := range mono {
		o.Pan = 0
	}
	m.Centred = len(mono)
}

func readOutput(d []byte, k *pblock) (Output, bool) {
	var o Output
	a := findByCT(k.kids, 0x1029)
	if len(a) == 0 || a[0].size < 60 {
		return o, false
	}
	p := a[0].off + 3
	o.DB = float64(rdI32(d, p)) / 10
	o.Muted = d[p+4] == 1
	l, r := rdI32(d, p+12), rdI32(d, p+40)
	if l >= -100 && l <= 100 && r >= -100 && r <= 100 {
		if r == 0 {
			o.Pan, o.mono = float64(l)/100, true
		} else {
			o.Pan = float64(l+r) / 200
		}
	}
	for _, b := range findByCT(k.kids, 0x260E) {
		if o.uid != "" {
			break // further assignments of the same output: keep the first
		}
		// u16 bus number, two flag bytes (0 = path inactive), u32, 2a 00 00 00, id, ..., name
		if b.off+20 <= len(d) {
			if d[b.off+4] == 0 || bytes.Equal(d[b.off+8:b.off+12], []byte{0, 0, 0, 0}) && d[b.off+5] == 0 {
				o.Muted = true
			}
			w := d[b.off+2 : b.off+b.size]
			if i := bytes.Index(w, []byte{0x2a, 0, 0, 0}); i >= 0 && i+12 <= len(w) {
				o.uid = string(w[i+4 : i+12])
			}
			if n := len(w) - 2; n > 34 {
				o.Bus = strings.Trim(strings.Map(func(r rune) rune {
					if r < 32 || r > 126 {
						return -1
					}
					return r
				}, string(w[34:])), " ")
			}
		}
	}
	return o, true
}

func readPlugin(d []byte, b *pblock) (Plugin, bool) {
	t := d[b.off+2 : b.off+b.size]
	head := t
	if len(head) > 80 {
		head = head[:80]
	}
	var p Plugin
	for _, m := range codeRe.FindAllString(string(head), -1) {
		for _, pre := range []string{"ksWV", "VSTw", "FabF", "SToy", "Digi", "MCSP", "sftb", "BFD ", "Avid", "Jptr"} {
			if i := strings.Index(m, pre); i >= 0 && p.Code == "" {
				j := bytes.Index(head, []byte(pre))
				if j+12 <= len(head) {
					p.Code = string(head[j : j+12])
				}
			}
		}
	}
	if p.Code == "" {
		return p, false
	}
	if e := b.off + b.size; e < len(d) {
		p.Active = d[e] != 0
	}
	if m := wavesNameRe.FindSubmatch(t); m != nil {
		p.Name = string(m[1])
	}
	if m := wavesParamRe.FindSubmatch(t); m != nil {
		for _, f := range strings.Fields(string(m[1])) {
			v, err := strconv.ParseFloat(f, 64)
			if err != nil {
				v = math.NaN()
			}
			p.Params = append(p.Params, v)
		}
	}
	switch {
	case strings.HasPrefix(p.Code, "FabFFQ2p"):
		p.Bands = proQ2Bands(t)
	case strings.HasPrefix(p.Code, "FabFFQ3p"):
		p.Bands = proQ3Bands(t)
	case strings.HasPrefix(p.Code, "DigiRvrb"):
		p.State = dverbState(t)
	case strings.HasPrefix(p.Code, "Digi"):
		p.State = taggedState(t)
	}
	p.Settings = readSettings(p, t)
	p.JUCE = juceXML(t)
	return p, true
}

// proQ2Bands decodes 24 bands of 7 tagged big-endian values: used (1 = on), log2 frequency,
// gain, normalised Q, shape, slope, placement. Tags: "d_" float64, "l_" int32.
func proQ2Bands(t []byte) []EQBand {
	i := bytes.Index(t, []byte("Complete Controls State"))
	if i < 0 {
		return nil
	}
	j := bytes.Index(t[i:], []byte{'l', '_', 0, 0})
	if j < 0 {
		return nil
	}
	i += j
	var v []float64
	for len(v) < 24*7 && i+8 <= len(t) {
		switch {
		case bytes.HasPrefix(t[i:], []byte{'d', '_', 0, 0}) && i+12 <= len(t):
			v = append(v, math.Float64frombits(binary.BigEndian.Uint64(t[i+4:])))
			i += 12
		case bytes.HasPrefix(t[i:], []byte{'l', '_', 0, 0}):
			v = append(v, float64(int32(binary.BigEndian.Uint32(t[i+4:]))))
			i += 8
		default:
			i = len(t)
		}
	}
	var out []EQBand
	for k := 0; k+7 <= len(v); k += 7 {
		if v[k] == 1 {
			out = append(out, EQBand{math.Exp2(v[k+1]), v[k+2], 0.025 * math.Pow(1600, v[k+3]), int(v[k+4])})
		}
	}
	return out
}

// taggedState reads "d_name" / "l_name" records: a NUL-terminated tag padded to 4 bytes, then a
// big-endian float64 or int32.
func taggedState(t []byte) map[string]float64 {
	i := bytes.Index(t, []byte("Complete Controls State"))
	if i < 0 {
		return nil
	}
	i += 23
	for i+4 < len(t) && !(t[i+1] == '_' && (t[i] == 'd' || t[i] == 'l')) {
		i++
	}
	out := map[string]float64{}
	for i+8 <= len(t) && t[i+1] == '_' {
		n := bytes.IndexByte(t[i:], 0)
		if n < 2 || n > 24 {
			break
		}
		q := i + (n/4+1)*4
		switch {
		case t[i] == 'd' && q+8 <= len(t):
			out[string(t[i+2:i+n])] = math.Float64frombits(binary.BigEndian.Uint64(t[q:]))
			i = q + 8
		case t[i] == 'l' && q+4 <= len(t):
			out[string(t[i+2:i+n])] = float64(int32(binary.BigEndian.Uint32(t[q:])))
			i = q + 4
		default:
			return out
		}
	}
	return out
}

// proQ3Bands: "FFBS", u32, count, then 24 bands of 13 little-endian float32: used, enabled,
// log2 frequency, gain, dynamic range (3 values), normalised Q, shape, slope, ...
func proQ3Bands(t []byte) []EQBand {
	i := bytes.Index(t, []byte("FFBS"))
	if i < 0 {
		return nil
	}
	i += 12
	f := func(k int) float64 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(t[i+4*k:])))
	}
	var out []EQBand
	for b := 0; b < 24 && i+4*13*(b+1) <= len(t); b++ {
		k := b * 13
		if f(k) == 1 && f(k+1) == 1 {
			out = append(out, EQBand{math.Exp2(f(k + 2)), f(k + 3), 0.025 * math.Pow(1600, f(k+7)), int(f(k + 8))})
		}
	}
	return out
}

// dverbState: normalised big-endian int32 controls. Positions were worked out by comparing a
// 100% wet return with insert reverbs, so treat them as likely rather than certain.
func dverbState(t []byte) map[string]float64 {
	i := bytes.Index(t, []byte("DigiRvrb")) + 16 + 32
	if i+36 > len(t) {
		return nil
	}
	v := func(k int) float64 {
		return (float64(int32(binary.BigEndian.Uint32(t[i+4*k:])))/(1<<31) + 1) / 2
	}
	return map[string]float64{"filter": v(2), "mix": v(3), "decay": v(6)}
}

// juceXML returns the text of a JUCE binary XML block ("VC2!", little-endian length, text).
func juceXML(t []byte) []byte {
	i := bytes.Index(t, []byte("VC2!"))
	if i < 0 || i+8 > len(t) {
		return nil
	}
	n := int(binary.LittleEndian.Uint32(t[i+4:]))
	if n <= 0 || i+8+n > len(t) {
		return nil
	}
	x := t[i+8 : i+8+n]
	if j := bytes.IndexByte(x, 0); j >= 0 {
		x = x[:j]
	}
	if !bytes.Contains(x, []byte("<SessionChunkData")) {
		return nil
	}
	return append([]byte(nil), x...)
}

// namePlugins gives every plug-in the name Pro Tools shows for its type code.
func namePlugins(d []byte, top []*pblock, m *Mixer) {
	if m == nil {
		return
	}
	names := map[string]string{}
	for _, b := range findByCT(top, 0x1017) { // name, then three 4-char codes stored reversed
		n, after := readPTString(d, b.off+3)
		if n != "" && after+12 <= len(d) {
			names[reverse4(string(d[after:after+12]))] = strings.TrimSpace(n)
		}
	}
	for t := range m.Tracks {
		for i := range m.Tracks[t].Plugins {
			p := &m.Tracks[t].Plugins[i]
			if n := names[p.Code]; n != "" {
				p.Title = n
				continue
			}
			for k, n := range names { // same plug-in in another channel format
				if len(p.Code) >= 8 && len(k) >= 8 && k[:8] == p.Code[:8] {
					p.Title = n
					break
				}
			}
		}
	}
}

// timeline turns a stored list into a curve by timeline sample, its values multiplied by
// scale (pan and mute are stored as plain numbers, read as tenths).
func timeline(l autoList, scale float64, tick func(uint64) int64) Envelope {
	e := make(Envelope, len(l.pts))
	for i, p := range l.pts {
		at := l.base + p.At
		if l.ticks() && tick != nil {
			at = tick(uint64(p.At))
		}
		e[i] = GainPoint{at, p.DB * scale}
	}
	return e
}
