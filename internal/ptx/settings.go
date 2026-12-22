package ptx

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Setting is one readable control of a plug-in, as the user would see it.
type Setting struct {
	Name, Value string
}

var (
	autoTuneParamRe = regexp.MustCompile(`<PARAM id="([^"]+)" value="([^"]*)"/>`)
	autoTuneKeyRe   = regexp.MustCompile(`ScaleGivenKey="(\d+)" ScaleGivenScale="(\d+)"`)
	wavesPresetRe   = regexp.MustCompile(`<Preset Name="([^"]*)"`)
	noteNames       = []string{"C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"}
	autoTuneScales  = []string{"Major", "Minor", "Chromatic"}
	autoTuneVoices  = []string{"Soprano", "Alto/Tenor", "Low Male", "Instrument", "Bass Instrument"}
)

func num(v float64, unit string) string {
	s := strconv.FormatFloat(v, 'f', 1, 64)
	s = strings.TrimSuffix(s, ".0")
	if unit != "" {
		s += " " + unit
	}
	return s
}

func onOff(v float64) string {
	if v >= 0.5 {
		return "on"
	}
	return "off"
}

func pick(names []string, v float64) string {
	if i := int(math.Round(v)); i >= 0 && i < len(names) {
		return names[i]
	}
	return num(v, "")
}

// readable reports whether b is a plain name: printable text, no control characters.
func readable(b []byte) bool {
	s := string(b)
	if !utf8.ValidString(s) || strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// readSettings lists what can be read with certainty from a plug-in's saved state. Makers keep
// most states in formats of their own; only what is named or confirmed is shown.
func readSettings(p Plugin, t []byte) []Setting {
	var out []Setting
	add := func(n, v string) { out = append(out, Setting{n, v}) }
	switch {
	case strings.HasPrefix(p.Code, "Jptr"): // Antares Auto-Tune
		if ms := autoTuneParamRe.FindAllSubmatch(t, -1); len(ms) > 0 {
			v := map[string]float64{}
			for _, m := range ms {
				if f, err := strconv.ParseFloat(string(m[2]), 64); err == nil {
					v[string(m[1])] = f
				}
			}
			if k, ok := v["KeyP"]; ok {
				add("Key", pick(noteNames, k))
			}
			if s, ok := v["ScaP"]; ok {
				add("Scale", pick(autoTuneScales, s))
			}
			if r, ok := v["RetK"]; ok {
				add("Retune speed", num(r, "ms"))
			}
			if h, ok := v["HumK"]; ok {
				add("Humanize", num(h, ""))
			}
			if f, ok := v["FlexTune_ID"]; ok {
				add("Flex-Tune", num(f, ""))
			}
			if n, ok := v["NaVK"]; ok {
				add("Natural vibrato", num(n, ""))
			}
			if c, ok := v["ClassicMode_ID"]; ok {
				add("Classic mode", onOff(c))
			}
			if t, ok := v["ATyP"]; ok {
				add("Input type", pick(autoTuneVoices, t))
			}
			if tr, ok := v["Transpose_ID"]; ok && tr != 0 {
				add("Transpose", num(tr, "semitones"))
			}
			if f, ok := v["ForB"]; ok {
				add("Formant", onOff(f))
			}
		} else if m := autoTuneKeyRe.FindSubmatch(t); m != nil {
			k, _ := strconv.Atoi(string(m[1]))
			s, _ := strconv.Atoi(string(m[2]))
			add("Key", pick(noteNames, float64(k)))
			add("Scale", pick(autoTuneScales, float64(s)))
		}
	case strings.HasPrefix(p.Code, "ksWV"): // Waves: the preset name; the values carry no names
		if m := wavesPresetRe.FindSubmatch(t); m != nil && len(m[1]) > 0 {
			add("Preset", string(m[1]))
		}
	case strings.HasPrefix(p.Code, "FabF"):
		if i := bytes.Index(t, []byte("FabFilter Preset Name")); i >= 0 {
			r := bytes.TrimLeft(t[i+21:], "\x00")
			if j := bytes.IndexByte(r, 0); j > 1 && j < 80 && readable(r[:j]) {
				add("Preset", string(r[:j]))
			}
		}
	case strings.HasPrefix(p.Code, "Digi47e3") || strings.HasPrefix(p.Code, "Digi1be3"):
		st := p.State
		if st["in 1"] == 1 && st["hprg"] == 1 {
			add("High-pass", num(st["frq1"], "Hz"))
		}
		for k := 1; k <= 6; k++ {
			n := strconv.Itoa(k)
			g, ok := st["gai"+n]
			if !ok || math.Abs(g) < 0.05 || (st["in "+n] == 0 && strings.HasPrefix(p.Code, "Digi47e3")) {
				continue
			}
			kind := "bell"
			if k == 2 && st["lfrg"] == 1 {
				kind = "low shelf"
			}
			if k == 6 && st["hfrg"] == 1 {
				kind = "high shelf"
			}
			add(kind+" "+num(st["frq"+n], "Hz"), fmt.Sprintf("%+.1f dB, Q %.2f", g, st["bnd"+n]))
		}
		if st["in 7"] == 1 && st["lprg"] == 1 && st["frq7"] < 19000 {
			add("Low-pass", num(st["frq7"], "Hz"))
		}
	case strings.HasPrefix(p.Code, "Digidn3"): // Dynamics III
		st := p.State
		if v, ok := st["sldC"]; ok {
			add("Threshold", num(v, "dB"))
		}
		if v, ok := st["sld2"]; ok {
			add("Ratio", num(v, "")+":1")
		}
		if v, ok := st["sld1"]; ok {
			add("Attack", num(v*1000, "ms"))
		}
		if v, ok := st["sld3"]; ok {
			add("Release", num(v*1000, "ms"))
		}
	case strings.HasPrefix(p.Code, "DigiRvrb"):
		if v, ok := p.State["mix"]; ok {
			add("Mix", num(v*100, "%"))
		}
	}
	return out
}
