package ptx

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestEnvelope(t *testing.T) {
	e := Envelope{{100, 0}, {200, -10}, {300, -10}}
	for _, c := range [][2]float64{{0, 0}, {150, -5}, {250, -10}, {999, -10}} {
		if v := e.At(int64(c[0])); math.Abs(v-c[1]) > 1e-9 {
			t.Errorf("At(%v) = %v, want %v", c[0], v, c[1])
		}
	}
	f := Envelope{{0, 0}, {100, -144}}
	if v := f.At(50); v > -6 || v < -18 {
		t.Errorf("a fade to silence is half way at %v dB", v)
	}
	if !(Envelope{{0, 1}, {5, 1}}).Flat(1) || (Envelope{{0, 1}, {5, 2}}).Flat(1) {
		t.Error("Flat")
	}
}

func TestReadAutoList(t *testing.T) {
	// three points, tenths of a dB: 0 at the base, 0 at 6047999, -144 at 6638048
	b := append([]byte{}, autoTag...)
	b = binary.LittleEndian.AppendUint32(b, 32)
	b = append(b, 0, 0, 3, 0, 0, 0, 2, 0, 2, 0)
	b = append(b, make([]byte, 8)...)
	b = append(b, 0, 0)
	b = binary.LittleEndian.AppendUint32(b, 6047999)
	b = append(b, 0, 0)
	b = binary.LittleEndian.AppendUint32(b, 6638048)
	b = binary.LittleEndian.AppendUint16(b, uint16(0xFA60))
	l := readAutoList(b, 0)
	if !l.valid || len(l.pts) != 3 || l.pts[2].At != 6638048 || l.pts[2].DB != -144 || l.size != len(b) {
		t.Fatalf("%+v", l)
	}
	if g := clipGain([]autoList{l}, 0, 5); g == nil || g[1].At != 6047999 {
		t.Fatal("clip gain from a base of 0", g)
	}
}

func TestReadAutoListParts(t *testing.T) {
	// a pan list on the grid written in two passes, as Pro Tools saved it (ADLIB.dup7.08)
	b := []byte{0x01, 0x46, 0x01, 0x00, 0x50, 0x00, 0x00, 0x00, 0x01, 0x00, 0x0a, 0x00, 0x00, 0x00, 0x02, 0x00,
		0x02, 0x00, 0x00, 0x10, 0xa5, 0xd4, 0xe8, 0x00, 0x00, 0x00, 0x9c, 0xff,
		0x20, 0xaf, 0x56, 0x07, 0x9c, 0xff, 0x20, 0x2f, 0x53, 0x12, 0x9c, 0xff,
		0x06, 0x00, 0x20, 0x17, 0x2f, 0x6c, 0xeb, 0x00, 0x00, 0x00, 0x9c, 0xff,
		0x67, 0x6c, 0x61, 0x0c, 0x9c, 0xff, 0xa8, 0x6c, 0x61, 0x0c, 0xd6, 0xff, 0xf1, 0x5c, 0x7d, 0x0c, 0xd6, 0xff,
		0x32, 0x5d, 0x7d, 0x0c, 0x3d, 0x00, 0xa3, 0x3d, 0xb3, 0x0c, 0x3d, 0x00, 0xe4, 0x3d, 0xb3, 0x0c, 0x9c, 0xff}
	l := readAutoList(b, 0)
	if !l.valid || !l.ticks() || len(l.pts) != 9 || l.size != len(b) {
		t.Fatalf("%+v", l)
	}
	want := []GainPoint{{0, -10}, {123121440, -10}, {207711335, -10}, {207711400, -4.2}, {209542385, -4.2},
		{209542450, 6.1}, {213073315, 6.1}, {213073380, -10}, {307441440, -10}}
	for i, p := range want {
		if l.pts[i].At != p.At || math.Abs(l.pts[i].DB-p.DB) > 1e-9 {
			t.Fatalf("point %d: %+v, want %+v", i, l.pts[i], p)
		}
	}
}
