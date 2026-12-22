package flp

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

func chunk(t *testing.T, w []byte, id uint32) []byte {
	for p := 4; p+12 <= len(w); {
		n := int(binary.LittleEndian.Uint64(w[p+4:]))
		if binary.LittleEndian.Uint32(w[p:]) == id {
			return w[p+12 : p+12+n]
		}
		p += 12 + n
	}
	t.Fatalf("no chunk %d", id)
	return nil
}

func TestJUCEState(t *testing.T) {
	xml := []byte(`<?xml version="1.0" encoding="UTF-8"?> <SessionChunkData><ChunkForVersion ChunkVersion="9.0.0"><Parameters><ATJUCE><PARAM id="KeyP" value="10.0"/></ATJUCE></Parameters></ChunkForVersion></SessionChunkData>`)
	w, err := withJUCEState(vstArtist, xml)
	if err != nil {
		t.Fatal(err)
	}
	st := chunk(t, w, 53)
	n := int(binary.LittleEndian.Uint64(st[0x54:]))
	s := st[0x5c : 0x5c+n]
	ck := bytes.Index(s, []byte("CcnK"))
	if int(binary.BigEndian.Uint32(s[ck+4:])) != len(s)-ck-8 {
		t.Fatal("fxb size")
	}
	v := bytes.Index(s, []byte("VC2!"))
	l := int(binary.LittleEndian.Uint32(s[v+4:]))
	got := s[v+8 : v+8+l]
	if !bytes.HasPrefix(got, []byte("<SessionChunkData>")) || !bytes.HasSuffix(got, []byte("</SessionChunkData>")) {
		t.Fatalf("xml %q", got[:40])
	}
	if int(binary.BigEndian.Uint32(s[v-4:])) != len(s)-v || !bytes.HasSuffix(s, []byte("JUCEPrivateData")) {
		t.Fatal("chunk size or private data")
	}
	if !bytes.Equal(st[0x5c+n:], chunk(t, vstArtist, 53)[len(chunk(t, vstArtist, 53))-len(st[0x5c+n:]):]) {
		t.Fatal("controller state changed")
	}
	if !bytes.Equal(chunk(t, w, 55), chunk(t, vstArtist, 55)) {
		t.Fatal("path changed")
	}
}

func TestSameVSTModes(t *testing.T) {
	at := ptx.Plugin{Code: "JptrATLvZTat", Active: true, JUCE: []byte(`<SessionChunkData></SessionChunkData>`)}
	vstInstalled = func(*vstPlugin) bool { return false }
	if _, _, ok := sameVST(at, PluginsMixed); ok {
		t.Fatal("mixed without the plug-in")
	}
	if _, _, ok := sameVST(at, PluginsFL); ok {
		t.Fatal("fl mode")
	}
	fx, carried, ok := sameVST(at, PluginsSame)
	if !ok || !carried || fx.plugin != "Fruity Wrapper" || fx.label != "Auto-Tune Artist" {
		t.Fatal("same mode", ok, carried, fx.label)
	}
	vstInstalled = func(*vstPlugin) bool { return true }
	if _, carried, ok := sameVST(ptx.Plugin{Code: "JptrATunATun"}, PluginsMixed); !ok || carried {
		t.Fatal("pro without readable state")
	}
}

func TestProKeyScale(t *testing.T) {
	d, ok := proKeyScale(vstPro, []ptx.Setting{{Name: "Key", Value: "Bb"}, {Name: "Scale", Value: "Major"}})
	// what FL saved with Bb major
	if !ok || !bytes.Equal(d[548:556], []byte{0, 0, 0, 0, 0x2f, 0xba, 0x68, 0x3f}) {
		t.Fatalf("% x", d[548:556])
	}
	// Bb minor, as FL saved it
	if d, ok := proKeyScale(vstPro, []ptx.Setting{{Name: "Key", Value: "Bb"}, {Name: "Scale", Value: "Minor"}}); !ok || !bytes.Equal(d[548:552], []byte{0x25, 0x49, 0x12, 0x3d}) {
		t.Fatalf("minor % x", d[548:552])
	}
}
