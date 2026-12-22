package flp

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

// PluginMode says which effects FLPTX puts in FL's mixer.
type PluginMode int

const (
	// PluginsMixed uses the session's own plug-in when it is installed, FL's effects otherwise.
	PluginsMixed PluginMode = iota
	// PluginsFL uses FL Studio's own effects only.
	PluginsFL
	// PluginsSame uses the session's own plug-ins only, installed or not.
	PluginsSame
)

// ParsePluginMode reads "mixed", "fl" or "same".
func ParsePluginMode(s string) PluginMode {
	switch strings.ToLower(s) {
	case "fl", "equivalent", "equivalents":
		return PluginsFL
	case "same", "identical":
		return PluginsSame
	}
	return PluginsMixed
}

func (m PluginMode) String() string {
	return [...]string{"mixed", "fl", "same"}[m]
}

// A Fruity Wrapper event (213) as FL Studio 21 saved it, with the plug-in's state in chunk 53.
//
//go:embed vst/artist.bin
var vstArtist []byte

//go:embed vst/pro.bin
var vstPro []byte

type vstPlugin struct {
	prefix string // Pro Tools type code
	name   string // as shown in FL
	file   string // .vst3 bundle name
	data   []byte
	juce   bool // the Pro Tools state can be carried over as it is
}

var vstPlugins = []vstPlugin{
	{prefix: "JptrATLv", name: "Auto-Tune Artist", file: "Auto-Tune Artist.vst3", data: vstArtist, juce: true},
	{prefix: "JptrATun", name: "Auto-Tune Pro", file: "Auto-Tune.vst3", data: vstPro},
}

// vstHeader is the plug-in header (event 212) of a VST in FL Studio 21.
var vstHeader = func() []byte {
	h := append([]byte{}, fxWrapper...)
	copy(h[8:], i32s(2, 0, 0x141))
	copy(h[44:], i32s(0x3d4, 0x264)) // editor size
	return h
}()

func findVST(p ptx.Plugin) *vstPlugin {
	for i := range vstPlugins {
		if strings.HasPrefix(p.Code, vstPlugins[i].prefix) {
			return &vstPlugins[i]
		}
	}
	return nil
}

// vstInstalled tells whether the plug-in is in the usual VST3 folder of this computer.
var vstInstalled = func(v *vstPlugin) bool {
	var dirs []string
	switch runtime.GOOS {
	case "windows":
		pf := os.Getenv("CommonProgramFiles")
		if pf == "" {
			pf = `C:\Program Files\Common Files`
		}
		dirs = []string{filepath.Join(pf, "VST3"), filepath.Join(pf, "VST3", "Antares")}
	case "darwin":
		home, _ := os.UserHomeDir()
		dirs = []string{"/Library/Audio/Plug-Ins/VST3", filepath.Join(home, "Library/Audio/Plug-Ins/VST3")}
	}
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, v.file)); err == nil {
			return true
		}
	}
	return false
}

// sameVST gives the session's own plug-in for FL when the mode allows it. carried tells whether
// the settings came along.
func sameVST(p ptx.Plugin, mode PluginMode) (fx flFx, carried, ok bool) {
	if mode == PluginsFL {
		return fx, false, false
	}
	v := findVST(p)
	if v == nil || mode == PluginsMixed && !vstInstalled(v) {
		return fx, false, false
	}
	data := v.data
	if v.prefix == "JptrATun" {
		data, carried = proKeyScale(v.data, p.Settings)
	}
	if v.juce && p.JUCE != nil {
		if d, err := withJUCEState(v.data, p.JUCE); err == nil {
			data, carried = d, true
		}
	}
	return flFx{label: v.name, plugin: "Fruity Wrapper", data: data}, carried, true
}

// withJUCEState puts a JUCE plug-in's XML into a Fruity Wrapper event, in place of the state
// saved with it. The VST3 state is "VstW" (16 bytes), then an fxb bank ("CcnK", big-endian
// size, "FBCh" ... 128 spare bytes, big-endian chunk size), then the chunk: "VC2!",
// little-endian length, the XML, and JUCE's private data.
func withJUCEState(wrapper, xml []byte) ([]byte, error) {
	if i := bytes.Index(xml, []byte("?>")); i >= 0 && bytes.HasPrefix(xml, []byte("<?xml")) {
		xml = bytes.TrimLeft(xml[i+2:], " \r\n\t")
	}
	return editChunk(wrapper, 53, func(st []byte) ([]byte, error) {
		const head = 0x50
		if len(st) < head+12 || binary.LittleEndian.Uint32(st[head:]) != 3 {
			return nil, errBadTemplate
		}
		n := int(binary.LittleEndian.Uint64(st[head+4:]))
		s := st[head+12:]
		if n > len(s) {
			return nil, errBadTemplate
		}
		s, rest := s[:n], s[n:]
		ck := bytes.Index(s, []byte("CcnK"))
		v := bytes.Index(s, []byte("VC2!"))
		if ck < 0 || v < ck+12 || v+8 > len(s) {
			return nil, errBadTemplate
		}
		old := int(binary.LittleEndian.Uint32(s[v+4:]))
		if v+8+old > len(s) {
			return nil, errBadTemplate
		}
		var b bytes.Buffer
		b.Write(s[:v])
		b.WriteString("VC2!")
		binary.Write(&b, binary.LittleEndian, uint32(len(xml)))
		b.Write(xml)
		b.Write(s[v+8+old:])
		ns := b.Bytes()
		binary.BigEndian.PutUint32(ns[ck+4:], uint32(len(ns)-ck-8))
		binary.BigEndian.PutUint32(ns[v-4:], uint32(len(ns)-v))
		out := append([]byte{}, st[:head]...)
		out = binary.LittleEndian.AppendUint32(out, 3)
		out = binary.LittleEndian.AppendUint64(out, uint64(len(ns)))
		out = append(out, ns...)
		return append(out, rest...), nil
	})
}

type tmplErr string

func (e tmplErr) Error() string { return string(e) }

const errBadTemplate = tmplErr("unexpected plug-in template")

// editChunk rewrites one chunk (u32 id, u64 size, data) of a Fruity Wrapper event, after its
// u32 version.
func editChunk(w []byte, id uint32, f func([]byte) ([]byte, error)) ([]byte, error) {
	out := append([]byte{}, w[:4]...)
	found := false
	for p := 4; p < len(w); {
		if p+12 > len(w) {
			return nil, errBadTemplate
		}
		cid := binary.LittleEndian.Uint32(w[p:])
		n := int(binary.LittleEndian.Uint64(w[p+4:]))
		if p+12+n > len(w) {
			return nil, errBadTemplate
		}
		d := w[p+12 : p+12+n]
		if cid == id && !found {
			nd, err := f(d)
			if err != nil {
				return nil, err
			}
			d, found = nd, true
		}
		out = binary.LittleEndian.AppendUint32(out, cid)
		out = binary.LittleEndian.AppendUint64(out, uint64(len(d)))
		out = append(out, d...)
		p += 12 + n
	}
	if !found {
		return nil, errBadTemplate
	}
	return out, nil
}

// Auto-Tune Pro's VST state keeps its controls as little-endian floats from 0 to 1. Found by
// comparing projects saved with one control changed: the scale at 548 (Major 0, Minor 1/28,
// Chromatic 2/28) and the key at 552 (C 0 ... B 11, over 11).
const (
	proScaleAt = 548
	proKeyAt   = 552
)

var proScales = map[string]float32{"Major": 0, "Minor": 1.0 / 28, "Chromatic": 2.0 / 28}

// proKeyScale sets the key and scale read from the session. ok is false when they could not
// both be set; the key is still set when only the scale is unknown.
func proKeyScale(tmpl []byte, set []ptx.Setting) ([]byte, bool) {
	key, scale := -1, ""
	for _, x := range set {
		switch x.Name {
		case "Key":
			for i, n := range []string{"C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"} {
				if n == x.Value {
					key = i
				}
			}
		case "Scale":
			scale = x.Value
		}
	}
	if key < 0 || len(tmpl) < proKeyAt+4 {
		return tmpl, false
	}
	d := append([]byte{}, tmpl...)
	binary.LittleEndian.PutUint32(d[proKeyAt:], math.Float32bits(float32(key)/11))
	sc, ok := proScales[scale]
	if ok {
		binary.LittleEndian.PutUint32(d[proScaleAt:], math.Float32bits(sc))
	}
	return d, ok
}
