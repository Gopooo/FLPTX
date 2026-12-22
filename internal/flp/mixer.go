package flp

import (
	"github.com/alengaa/ptx-to-flp/internal/ptx"

	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	flInserts   = 127 // master + 125 + current
	flCurrent   = 126
	flMaxInsert = 125
	flSlots     = 10
	flUnity     = 12800
)

// FL's volume scale is exponential: a knob at x (1 = 100 %) plays (e^2.4x - 1) / (e^2.4 - 1). It gives what FL
// shows: 125 % is +5.6 dB (1.90) in the mixer, 14.06 % is -27.9 dB (0.04) on a channel.
const flCurve = 2.4

// flLevel converts dB to FL's mixer scale: 12800 = 0 dB, 16000 = +5.6 dB.
func flLevel(db float64) int32 {
	if db <= -100 {
		return 0
	}
	v := flUnity * math.Log(1+math.Pow(10, db/20)*(math.Exp(flCurve)-1)) / flCurve
	return int32(math.Round(math.Min(v, 16000)))
}

type flFx struct {
	label, plugin string
	data          []byte
	wet           bool // reverb, delay, doubler, compressor: makes a return worth hearing
}

type flInsert struct {
	name   string
	fx     []flFx
	routes map[int]int32 // target insert -> level
	volume int32
	pan    int32
	muted  bool
	color  []byte // RGBA, nil for FL's default
	off    []bool // per effect: bypassed
}

func i32s(v ...int) []byte {
	var b []byte
	for _, x := range v {
		b = binary.LittleEndian.AppendUint32(b, uint32(int32(x)))
	}
	return b
}

func ri(f float64) int { return int(math.Round(f)) }

// ---- effects ---------------------------------------------------------------

const (
	eqOff, eqLP, eqHP, eqLowShelf, eqBell, eqHighShelf = 0, 1, 3, 5, 6, 7
)

type eqBand struct {
	typ        int
	freq, gain float64
	q          float64
}

func eqWidth(t int, q float64) int {
	var w float64
	switch t {
	case eqHP, eqLP:
		w = (1 - math.Log2(q)/5) / 2
	case eqLowShelf, eqHighShelf:
		w = 1 - q/1.2
	default:
		w = 1/(3*q) - 0.01
	}
	return ri(math.Max(0.002, math.Min(1, w)) * 65536)
}

func eqFreq(f float64) int {
	f = math.Max(20, math.Min(20000, f))
	return ri(math.Log(f/20) / math.Log(1000) * 65536)
}

// fxEQ spreads the bands over as many Fruity Parametric EQ 2 as needed (7 bands each).
func fxEQ(label string, bands []eqBand) []flFx {
	sort.SliceStable(bands, func(a, b int) bool { return bands[a].freq < bands[b].freq })
	idle := []float64{90, 200, 500, 1500, 3000, 5000, 8000}
	var out []flFx
	total := (len(bands) + 6) / 7
	for n := 0; n < total; n++ {
		b := bands[n*7:]
		if len(b) > 7 {
			b = b[:7]
		}
		b = append([]eqBand{}, b...)
		for len(b) < 7 {
			b = append(b, eqBand{eqOff, idle[len(b)], 0, 1})
		}
		v := []int{2}
		for _, x := range b {
			v = append(v, ri(math.Max(-18, math.Min(18, x.gain))*100))
		}
		for _, x := range b {
			v = append(v, eqFreq(x.freq))
		}
		for _, x := range b {
			v = append(v, eqWidth(x.typ, x.q))
		}
		for _, x := range b {
			v = append(v, x.typ)
		}
		v = append(v, 0, 0, 0, 0, 0, 0, 0, 0)
		l := label
		if total > 1 {
			l = fmt.Sprintf("%s (%d)", label, n+1)
		}
		out = append(out, flFx{l, "Fruity Parametric EQ 2", append(i32s(v...), fxEQTail...), false})
	}
	return out
}

func fxComp(label string, thr, ratio, gain, attMS, relMS float64) flFx {
	return flFx{label, "Fruity Compressor",
		i32s(2, ri(thr*10), ri(ratio*10), ri(gain*10), ri(attMS*10), ri(relMS), 1, 1), true}
}

// reverbTrim lowers every reverb: at 100% wet Fruity Reeverb 2 is clearly louder than the plug-ins
// it stands in for. An estimate after a listener found the first version too wet.
const reverbTrim = -6.0

// fxReverb: level is the reverb level set inside the original plug-in, in dB; mix is its dry/wet
// control (1 = only reverb, as on a return).
func fxReverb(label string, decay, dampHz, level, mix float64) flFx {
	mix = math.Max(0, math.Min(1, mix))
	g := mix * math.Pow(10, (math.Max(-30, math.Min(0, level))+reverbTrim)/20)
	d := i32s(10001, 120, 150, 0, 60, 100, ri(math.Max(1, math.Min(200, decay*10))),
		ri(math.Max(5, math.Min(221, dampHz/100))), 100, 500, 0, ri(128*(1-mix)), ri(40*g), ri(128*g), 0, 0)
	return flFx{label, "Fruity Reeverb 2", append(d, 1, 0), true}
}

// fxDelay: time in 1/48 of a step (192 = 1/4 note), no dry signal.
func fxDelay(label string, time, fb int, dry int, pingpong bool) flFx {
	mode := 0
	if pingpong {
		mode = 2
	}
	return flFx{label, "Fruity Delay 2", i32s(0, 128, dry, fb, time, 0, mode, 100), true}
}

var noteRe = regexp.MustCompile(`1/(\d+)`)

func delayTime(track string) int {
	if m := noteRe.FindStringSubmatch(track); m != nil {
		if n, _ := strconv.Atoi(m[1]); n >= 1 && n <= 64 {
			return int(math.Min(768, 768/float64(n)))
		}
	}
	return 192
}

func param(p ptx.Plugin, i int, def float64) float64 {
	if i < len(p.Params) && !math.IsNaN(p.Params[i]) {
		return p.Params[i]
	}
	return def
}

// convertPlugin maps a Pro Tools insert to FL's own effects. ok is false when nothing fits.
// A label with "(approx)" means the settings are a starting point, not the original values.
// ret tells whether the track is an effect return (nothing but sends feeds it).
func convertPlugin(p ptx.Plugin, track string, ret bool, bpm float64) (out []flFx, ok bool) {
	name := p.Name
	low := strings.ToLower(track)
	isDelay := noteRe.MatchString(track) || strings.Contains(low, "delay") || strings.Contains(low, "ping")
	code := p.Code
	mix, dry := 0.2, 128 // for plug-ins whose dry/wet cannot be read
	if ret {
		mix, dry = 1, 0
	}
	has := func(s ...string) bool {
		for _, x := range s {
			if strings.HasPrefix(code, x) {
				return true
			}
		}
		return false
	}
	switch {
	case len(p.Bands) > 0:
		var b []eqBand
		for _, x := range p.Bands {
			t, q := eqBell, x.Q
			switch x.Shape {
			case 0:
				if math.Abs(x.Gain) < 0.05 {
					continue
				}
			case 1:
				t = eqLowShelf
			case 2:
				t = eqHP
			case 3:
				t = eqHighShelf
			case 4:
				t = eqLP
			default:
				continue
			}
			if t == eqLowShelf || t == eqHighShelf {
				q = 0.85
			}
			b = append(b, eqBand{t, x.Freq, x.Gain, q})
		}
		l := "Pro-Q 2"
		if has("FabFFQ3p") {
			l = "Pro-Q 3"
		}
		return fxEQ(l, b), true
	case has("FabFFQ2p", "FabFFQ3p"):
		return nil, true // nothing switched on
	case name == "REQ":
		var b []eqBand
		for k := 0; k < 6; k++ {
			on, typ := param(p, k*5, 0), param(p, k*5+1, 0)
			g, f, q := param(p, k*5+2, 0), param(p, k*5+3, 1000), param(p, k*5+4, 1)
			if on != 1 {
				continue
			}
			lowHalf := k < 3
			switch {
			case typ == 2 && lowHalf:
				b = append(b, eqBand{eqHP, f, 0, 0.707})
			case typ == 2 && f < 20000:
				b = append(b, eqBand{eqLP, f, 0, 0.707})
			case typ == 1 && g != 0 && lowHalf:
				b = append(b, eqBand{eqLowShelf, f, g, 0.707})
			case typ == 1 && g != 0:
				b = append(b, eqBand{eqHighShelf, f, g, 0.707})
			case typ == 0 && g != 0:
				b = append(b, eqBand{eqBell, f, g, math.Max(0.3, q)})
			}
		}
		return fxEQ("REQ", b), true
	case name == "DeEsser" || name == "RDeEsser":
		// A de-esser only acts on the "s". A fixed EQ cut in its place dulled the voice by several
		// dB when measured against an original mix, so it is left out.
		return nil, false
	case name == "RVerb":
		return []flFx{fxReverb("RVerb", param(p, 2, 2), param(p, 11, 5000), param(p, 19, -4), param(p, 3, 100)/100)}, true
	case name == "TrueVerb":
		return []flFx{fxReverb("TrueVerb (approx)", 0.5, 4500, param(p, 15, -6), mix)}, true
	case has("DigiRvrb"):
		if m, ok := p.State["mix"]; ok {
			return []flFx{fxReverb("D-Verb (approx)", 0.4+2*p.State["decay"], 20*math.Pow(1000, p.State["filter"]), 0, m)}, true
		}
		return []flFx{fxReverb("D-Verb (approx)", 2, 6000, 0, mix)}, true
	case has("VSTwN9AU"):
		return []flFx{fxReverb("Lexicon 224 (approx)", 2, 5000, -6, mix)}, true
	case name == "H-Delay":
		m := param(p, 6, 100) / 100
		step := param(p, 3, 60000/bpm) / (15000 / bpm) * 48
		// RealWorld values: 3 delay (ms), 4 note value of the sync (not the feedback), 6 dry/wet
		// (%), 7 feedback (%), 15 low-pass and 17 high-pass (Hz). The "Telephone" preset, which
		// does not repeat, has 0 at 7.
		ping := strings.Contains(low, "png") || strings.Contains(low, "ping")
		f := fxDelay("H-Delay", ri(math.Max(1, math.Min(768, step))), ri(math.Min(127, param(p, 7, 20)*1.28)), ri(128*(1-m)), ping)
		copy(f.data[4:], i32s(ri(128*m)))
		var b []eqBand
		if lo := param(p, 17, 0); m > 0.99 && lo > 25 {
			b = append(b, eqBand{eqHP, lo, 0, 0.707})
		}
		if hi := param(p, 15, 20000); m > 0.99 && hi > 500 && hi < 18000 {
			b = append(b, eqBand{eqLP, hi, 0, 0.707})
		}
		return append([]flFx{f}, fxEQ("H-Delay filters", b)...), true
	case has("Avidmdl3", "SToyECHB") && isDelay:
		l := "Mod Delay III"
		if has("SToy") {
			l = "EchoBoy"
		}
		return []flFx{fxDelay(l+" (approx)", delayTime(track), 45, dry, strings.Contains(low, "ping"))}, true
	case name == "Doubler":
		return []flFx{{"Doubler (approx)", "Fruity Stereo Enhancer", i32s(0, 256, 0, 300, 0, 0), true}}, true
	case name == "Renaissance Vox":
		c := param(p, 0, -5)
		return []flFx{fxComp("RVox (approx)", c-10, 3, math.Max(0, -c/2), 5, 100)}, true
	case name == "CLA-76":
		return []flFx{fxComp("CLA-76 (approx)", -18, 4, 4, 1, 60)}, true
	case name == "C1Comp":
		return []flFx{fxComp("C1 (approx)", param(p, 17, -12), math.Max(1, param(p, 14, 2)), 0, 10, 100)}, true
	case name == "PuigChild" || has("BFD F660", "VSTw83AU", "VSTwVAAU"):
		return []flFx{fxComp("Fairchild (approx)", -14, 2, 1, 5, 300)}, true
	case has("sftbcl"):
		return []flFx{fxComp("CL 1B (approx)", -16, 3, 3, 5, 150)}, true
	case name == "JJP-Vocals":
		return []flFx{fxComp("JJP-Vocals (approx)", -14, 2, 2, 5, 120)}, true
	case has("VSTwL9AU"):
		return []flFx{fxComp("SSL G Bus (approx)", -15, 4, 2, 3, 100)}, true
	case name == "SSLComp":
		if param(p, 0, 0) >= 10 {
			return nil, true // threshold so high that it does nothing
		}
		return []flFx{fxComp("SSLComp (approx)", param(p, 0, 0)-5, 2, param(p, 1, 0), 10, 100)}, true
	case name == "L3-LL":
		g := math.Max(0, math.Min(18, -param(p, 6, 0)))
		return []flFx{fxComp("L3 input gain", 0, 1, g, 1, 50), {"L3 limiter", "Fruity Limiter", fxLimiter, true}}, true
	case has("DigiTrim"):
		return nil, true // within about 1 dB of unity in every session seen so far
	case has("Digi47e3") && p.State != nil:
		st := p.State
		var b []eqBand
		out := func(g float64) bool { return math.Abs(g) >= 0.05 }
		if st["in 1"] == 1 && st["hprg"] == 1 {
			b = append(b, eqBand{eqHP, st["frq1"], 0, 0.707})
		}
		if st["in 7"] == 1 && st["lprg"] == 1 && st["frq7"] < 19000 {
			b = append(b, eqBand{eqLP, st["frq7"], 0, 0.707})
		}
		for k := 2; k <= 6; k++ {
			n := strconv.Itoa(k)
			if g := st["gai"+n]; st["in "+n] == 1 && out(g) {
				t := eqBell
				if k == 2 && st["lfrg"] == 1 {
					t = eqLowShelf
				}
				if k == 6 && st["hfrg"] == 1 {
					t = eqHighShelf
				}
				q := math.Max(0.3, st["bnd"+n])
				if t != eqBell {
					q = 0.85
				}
				b = append(b, eqBand{t, st["frq"+n], g, q})
			}
		}
		return fxEQ("EQ3 7-Band", b), true
	case has("Digidn3c") && p.State != nil:
		st := p.State
		return []flFx{fxComp("Dyn3 Compressor", st["sldC"], math.Max(1, math.Min(30, st["sld2"])), math.Max(0, st["sldG"]),
			st["sld1"]*1000, st["sld3"]*1000)}, true
	case has("Digidn3e"):
		return nil, true // expander/gate, nothing comparable needed on edited clips
	case name == "RComp":
		return []flFx{fxComp("RComp (approx)", param(p, 1, -15), 3, math.Max(0, param(p, 2, 0)), 10, 150)}, true
	case name == "API-2500":
		return []flFx{fxComp("API-2500 (approx)", -10, 3, 0, 10, 200)}, true
	case name == "Q10":
		var b []eqBand
		for k := 0; k < 10; k++ {
			t, g, f, q := param(p, k*5+1, 0), param(p, k*5+2, 0), param(p, k*5+3, 1000), param(p, k*5+4, 7)
			if param(p, k*5, 0) != 1 {
				continue
			}
			if t == 4 {
				b = append(b, eqBand{eqHP, f, 0, 0.707})
			} else if t == 0 && math.Abs(g) >= 0.05 {
				b = append(b, eqBand{eqBell, f, g, math.Max(0.5, q)})
			}
		}
		// one low cut is enough: keep the highest
		hp := -1
		for k := range b {
			if b[k].typ == eqHP && (hp < 0 || b[k].freq > b[hp].freq) {
				hp = k
			}
		}
		var c []eqBand
		for k := range b {
			if b[k].typ != eqHP || k == hp {
				c = append(c, b[k])
			}
		}
		return fxEQ("Q10", c), true
	case name == "SSLChannel" && len(p.Params) > 30:
		var b []eqBand
		bell := func(t int, g, f, q float64) {
			if math.Abs(g) >= 0.05 {
				b = append(b, eqBand{t, f, g, q})
			}
		}
		if hp := param(p, 27, 0); hp > 25 {
			b = append(b, eqBand{eqHP, hp, 0, 0.707})
		}
		if lp := param(p, 28, 30); lp >= 1 && lp < 20 { // kHz, 30 = off
			b = append(b, eqBand{eqLP, lp * 1000, 0, 0.707})
		}
		bell(eqLowShelf, param(p, 14, 0), param(p, 15, 60), 0.85)
		bell(eqBell, param(p, 16, 0), param(p, 17, 0.5)*1000, math.Max(0.4, param(p, 18, 1)))
		bell(eqBell, param(p, 19, 0), param(p, 20, 3)*1000, math.Max(0.4, param(p, 21, 1)))
		bell(eqHighShelf, param(p, 23, 0), param(p, 24, 8)*1000, 0.85)
		r := math.Max(1, param(p, 1, 1))
		g := math.Max(0, math.Min(20, param(p, 30, 0)))
		if r > 1 || g > 0 {
			out = append(out, fxComp("SSL comp", math.Min(0, param(p, 0, 0)), math.Min(30, r), g, 10, param(p, 3, 0.3)*1000))
		}
		return append(out, fxEQ("SSL EQ", b)...), true
	}
	return nil, false
}

// PluginTitle is a readable name for a plug-in.
func PluginTitle(p ptx.Plugin) string {
	if p.Name != "" {
		return p.Name
	}
	if p.Title != "" {
		return p.Title
	}
	for k, v := range map[string]string{
		"VSTwNAAU": "UAD Pultec EQP-1A", "VSTw41AU": "UAD Pultec Legacy", "VSTw19AU": "UAD Massive Passive",
		"VSTw1BAU": "UAD Variable Mu", "MCSPMcRE": "McDSP E606", "SToyFF17": "FilterFreak", "SToyECHB": "EchoBoy",
		"JptrATLv": "Auto-Tune Artist", "Digipcok": "HEAT", "Digi47e3": "EQ3 7-Band", "DigiPish": "Pitch II", "Digiclik": "Click", "JptrATun": "Auto-Tune Pro", "Digidn3e": "Dyn3 Expander/Gate", "Digidn3c": "Dyn3 Compressor/Limiter", "Digi1be3": "EQ3 1-Band",
		"FabFFQ3p": "FabFilter Pro-Q 3", "FabFFQ2p": "FabFilter Pro-Q 2", "FabFFC2p": "FabFilter Pro-C 2", "FabFFS2a": "FabFilter Saturn 2", "FabFFPMb": "FabFilter Pro-MB", "DigiTrim": "Trim (gain)", "SToyLAB3": "Little AlterBoy",
	} {
		if strings.HasPrefix(p.Code, k) {
			return v
		}
	}
	return strings.TrimSpace(p.Code)
}

// ---- mixer -----------------------------------------------------------------

// planMixer lays the Pro Tools mixer out on FL inserts. It returns the inserts (index 0 is the
// master), the insert of each playlist line and a report.
func planMixer(m *ptx.Mixer, lines []ptx.AudioLine, bpm float64, mo mixOpts) ([]flInsert, []int, string) {
	mode := mo.Mode
	lineIns := make([]int, len(lines))
	ins := []flInsert{{name: "Master", volume: flUnity, routes: map[int]int32{}}}
	if m == nil {
		return nil, lineIns, ""
	}
	byName := map[string]int{}
	for i, t := range m.Tracks {
		if _, dup := byName[t.Name]; !dup {
			byName[t.Name] = i
		}
	}
	insOf := map[int]int{}
	var order []int
	var add func(t int)
	add = func(t int) {
		if _, ok := insOf[t]; ok || len(order) >= flMaxInsert {
			return
		}
		order = append(order, t)
		insOf[t] = len(order)
	}
	for i, l := range lines {
		t, ok := byName[l.Name]
		if !ok {
			continue
		}
		add(t)
		lineIns[i] = insOf[t]
	}
	if len(order) == 0 {
		return nil, lineIns, ""
	}
	fed := map[int]bool{} // receives somebody's main output
	for k := 0; k < len(order); k++ {
		for j, o := range m.Tracks[order[k]].Outputs {
			if o.Target >= 0 {
				add(o.Target)
				if j == 0 {
					fed[o.Target] = true
				}
			}
		}
	}
	for i := range lines {
		if t, ok := byName[lines[i].Name]; ok {
			fed[t] = true
		}
	}
	var rep strings.Builder
	dead := map[int]string{}
	var missed, kept, unset []string
	for _, t := range order {
		tr := m.Tracks[t]
		x := flInsert{name: tr.Name, volume: flUnity, routes: map[int]int32{}}
		var miss []string
		wet := false
		var items []slotItem
		for _, p := range tr.Plugins {
			on := p.Active
			if v, carried, ok := sameVST(p, mode); ok {
				items = append(items, slotItem{fx: v, off: !on})
				if on {
					kept = append(kept, v.label)
					if !carried {
						unset = append(unset, tr.Name+": "+v.label)
					}
				}
				continue
			}
			var fx []flFx
			ok := false
			if mode != PluginsSame {
				fx, ok = convertPlugin(p, tr.Name, !fed[t], bpm)
			}
			if !ok {
				if on {
					miss = append(miss, PluginTitle(p))
				}
				if !mo.NoPlaceholders {
					items = append(items, slotItem{fx: placeholder(PluginTitle(p), on), off: true, hold: true})
				}
				continue
			}
			for _, f := range fx {
				items = append(items, slotItem{fx: f, off: !on})
			}
		}
		keep, dropped := fitSlots(items)
		for _, it := range keep {
			x.fx = append(x.fx, it.fx)
			x.off = append(x.off, it.off)
			wet = wet || it.fx.wet && !it.off
		}
		for _, it := range dropped {
			if !it.off {
				miss = append(miss, it.fx.label)
			}
		}
		if !fed[t] && !wet { // a return whose effect is missing would only double the dry voice
			why := strings.Join(miss, ", ")
			if why == "" {
				why = "no effect"
			}
			dead[t] = why
		} else if len(miss) > 0 {
			missed = append(missed, tr.Name+": "+strings.Join(miss, ", "))
		}
		if len(tr.Outputs) > 0 {
			o := tr.Outputs[0]
			x.volume, x.muted = flLevel(o.DB), o.Muted
			x.pan = int32(math.Round(o.Pan * 6400))
			if o.PanAuto != nil {
				x.pan = 0 // the moving pan is baked into the copies of the clips
			}
		}
		ins = append(ins, x)
	}
	sends := 0
	for k, t := range order {
		x := &ins[k+1]
		for j, o := range m.Tracks[t].Outputs {
			to, ok := insOf[o.Target]
			if o.Target < 0 {
				if j == 0 {
					x.routes[0] = flUnity
				}
				continue
			}
			if !ok {
				continue
			}
			if j == 0 {
				x.routes[to] = flUnity
				continue
			}
			if _, dup := x.routes[to]; dup {
				continue
			}
			lv := flLevel(o.DB)
			if _, off := dead[o.Target]; off || o.Muted {
				lv = 0
			}
			x.routes[to] = lv
			sends++
		}
		if len(x.routes) == 0 {
			x.routes[0] = flUnity
		}
	}
	// Pro Tools sessions often have nothing on the output. Keep FL's master from clipping; below
	// 0 dB this limiter does nothing.
	limited := false
	for _, x := range ins {
		for _, f := range x.fx {
			limited = limited || f.plugin == "Fruity Limiter"
		}
	}
	if !limited {
		ins[0].fx = append(ins[0].fx, flFx{"Safety limiter (added)", "Fruity Limiter", fxLimiter, false})
		rep.WriteString("  A safety limiter was added on the master (not in the session).\n")
	}
	nfx := 0
	for _, x := range ins {
		nfx += len(x.fx)
	}
	nfx -= len(kept)
	fmt.Fprintf(&rep, "  Mixer: %d tracks, %d sends, %d effects replaced by FL Studio ones, %d of the session's own plug-ins\n", len(order), sends, nfx, len(kept))
	if len(unset) > 0 {
		rep.WriteString("  Same plug-in but its settings could not be carried over (set them by hand):\n")
		for _, s := range unset {
			rep.WriteString("    " + s + "\n")
		}
	}
	rep.WriteString("  Volumes, pans and sends are the session's. Effects marked (approx) are starting points.\n")
	if m.Centred > 0 {
		fmt.Fprintf(&rep, "  All %d mono tracks are stored hard left in the session: they were put in the centre.\n", m.Centred)
	}
	if len(missed) > 0 {
		if mo.NoPlaceholders {
			rep.WriteString("  Active plug-ins with no FL match, left out:\n")
		} else {
			rep.WriteString("  Active plug-ins FL cannot load, in the mixer by name only (bypassed):\n")
		}
		for _, s := range missed {
			rep.WriteString("    " + s + "\n")
		}
	}
	var off []string
	for _, t := range order {
		if why, ok := dead[t]; ok {
			off = append(off, m.Tracks[t].Name+" ("+why+")")
		}
	}
	if len(off) > 0 {
		rep.WriteString("  Returns turned down because their effect is missing: " + strings.Join(off, "; ") + "\n")
	}
	return ins, lineIns, rep.String()
}

// plainMixer gives each track a named insert at 0 dB that goes straight to the master.
func plainMixer(lines []ptx.AudioLine) ([]flInsert, []int, string) {
	ins := []flInsert{{name: "Master", volume: flUnity, routes: map[int]int32{}}}
	at := make([]int, len(lines))
	byName := map[string]int{}
	for i, l := range lines {
		n, ok := byName[l.Name]
		if !ok && len(ins) <= flMaxInsert {
			n = len(ins)
			byName[l.Name] = n
			ins = append(ins, flInsert{name: l.Name, volume: flUnity, routes: map[int]int32{0: flUnity}})
		}
		at[i] = n
	}
	return ins, at, fmt.Sprintf("  Mixer: %d named tracks, no effects, no volume changes\n", len(ins)-1)
}

func flEvI32(id byte, v int) flEv { return flEv{id, i32s(v)} }

// mixerEvents writes the mixer in the FL Studio 20.8 layout.
func mixerEvents(ins []flInsert) []flEv {
	var ev []flEv
	var par []byte
	add := func(i, slot, id, v int) {
		par = append(par, 0, 0, 0, 0, byte(id), 31)
		par = binary.LittleEndian.AppendUint16(par, uint16(0x2000|i<<6|slot))
		par = binary.LittleEndian.AppendUint32(par, uint32(int32(v)))
	}
	par = append(par, 0, 0, 0, 0, 0, 0)
	par = binary.LittleEndian.AppendUint16(par, 0x4000)
	par = binary.LittleEndian.AppendUint32(par, flUnity)
	for i := 0; i < flInserts; i++ {
		x := flInsert{volume: flUnity, routes: map[int]int32{0: flUnity}}
		if i < len(ins) {
			x = ins[i]
		}
		if i == flCurrent {
			x.routes = nil // gets a copy of the selected track: must not reach the master
		}
		if x.color != nil {
			ev = append(ev, flEv{149, x.color})
		}
		if x.name != "" {
			ev = append(ev, flEv{204, utf16z(x.name)})
		}
		flags := 0x4c // effects on, track on, docked in the middle
		if i == 0 || i == flCurrent {
			flags = 0x0c
		}
		if x.muted {
			flags &^= 8
		}
		ev = append(ev, flEv{236, i32s(0, flags, 0)})
		for s := 0; s < flSlots; s++ {
			if s < len(x.fx) {
				f := x.fx[s]
				w := append([]byte{}, fxWrapper...)
				color := 0x565148
				if f.plugin == "Fruity Wrapper" {
					w = append([]byte{}, vstHeader...)
					color = 0x6d485a
				}
				copy(w, i32s(i, s))
				copy(w[36:], i32s(12+26*s, 96+26*s))
				ev = append(ev, flEv{201, utf16z(f.plugin)}, flEv{212, w}, flEv{203, utf16z(f.label)},
					flEvI32(155, 0), flEvI32(128, color))
				if f.plugin == "Fruity Wrapper" {
					ev = append(ev, flEv{41, []byte{0}})
				}
				ev = append(ev, flEv{213, f.data})
			}
			ev = append(ev, flEv{98, []byte{byte(s), 0}})
			on := 1
			if s < len(x.off) && x.off[s] {
				on = 0
			}
			add(i, s, 0, on)
			add(i, s, 1, flUnity)
		}
		for _, v := range [][2]int{{192, int(x.volume)}, {193, int(x.pan)}, {194, 0}, {208, 0}, {209, 0}, {210, 0},
			{216, 5777}, {217, 33145}, {218, 55825}, {224, 17500}, {225, 17500}, {226, 17500}} {
			add(i, 0, v[0], v[1])
		}
		to := make([]byte, flInserts)
		var keys []int
		for t := range x.routes {
			keys = append(keys, t)
		}
		sort.Ints(keys)
		for _, t := range keys {
			if i == 0 {
				continue
			}
			to[t] = 1
			if i < len(ins) {
				add(i, 0, 64+t, int(x.routes[t]))
			}
		}
		add(i, 0, 64+flCurrent, 0)
		in := -1
		if i == 0 {
			in = 0
		}
		ev = append(ev, flEv{235, to}, flEvI32(154, -1), flEvI32(147, in))
	}
	return append(ev, flEv{225, par})
}

type mixOpts struct {
	Mode           PluginMode
	NoPlaceholders bool
}

type slotItem struct {
	fx   flFx
	off  bool // bypassed
	hold bool // a name only: FL has nothing for it
}

// placeholder stands in for a plug-in FL cannot load: an effect that does nothing, named after
// the plug-in and bypassed, so the chain reads as in Pro Tools.
func placeholder(name string, on bool) flFx {
	l := name + " (not loaded)"
	if !on {
		l = name + " (off)"
	}
	return flFx{l, "Fruity Stereo Enhancer", i32s(0, 256, 0, 0, 0, 0), false}
}

// fitSlots keeps at most flSlots effects, in their order. Names only go first, then bypassed
// effects, starting from the end of the chain.
func fitSlots(items []slotItem) (keep, dropped []slotItem) {
	keep = append([]slotItem(nil), items...)
	for _, drop := range []func(slotItem) bool{
		func(it slotItem) bool { return it.hold },
		func(it slotItem) bool { return it.off },
		func(slotItem) bool { return true },
	} {
		for i := len(keep) - 1; i >= 0 && len(keep) > flSlots; i-- {
			if drop(keep[i]) {
				dropped = append(dropped, keep[i])
				keep = append(keep[:i], keep[i+1:]...)
			}
		}
	}
	return keep, dropped
}
