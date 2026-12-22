package ptx

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func block(ct uint16, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	o := binary.LittleEndian.AppendUint32([]byte{0x5a, 1, 0}, uint32(len(b)+2))
	return append(binary.LittleEndian.AppendUint16(o, ct), b...)
}

func u32(v ...uint32) (b []byte) {
	for _, x := range v {
		b = binary.LittleEndian.AppendUint32(b, x)
	}
	return b
}

func TestRewrite(t *testing.T) {
	make := func(name string) []byte {
		d := append([]byte("\x030010111100101011"), 0, 5, 0)
		d = d[:0x14]
		inner := block(0x1052, pascal(name))
		first := block(0x1054, u32(1), inner)
		second := block(0x2028, []byte{1, 2, 3})
		a := 0x14 + 11
		b := a + len(first)
		end := b + len(second)
		item := func(o int) []byte {
			return append(append([]byte{1, 4, 0, 1, 0}, u32(uint32(o))...), 0, 0, 0, 0, 0, 0)
		}
		level := func(ct uint16, o int) []byte {
			return append(append(binary.LittleEndian.AppendUint16(nil, ct), u32(uint32(o), 0)...), 0)
		}
		ix := block(2, u32(3),
			u32(1), level(0x1054, -1), u32(1), item(a),
			u32(2), level(0x1054, -1), level(0x1052, a), u32(1), item(a+13),
			u32(1), level(0x2028, -1), u32(1), item(b))
		return bytes.Join([][]byte{d, {0x5a, 1, 0, 4, 0, 0, 0}, u32(uint32(end)), first, second, ix}, nil)
	}
	d := make("Lead")
	if o, err := Rewrite(d, nil); err != nil || !bytes.Equal(o, d) {
		t.Fatal(err)
	}
	sp, _ := RenameTrack(d, "Lead", "A much longer name")
	if o, err := Rewrite(d, sp); err != nil || !bytes.Equal(o, make("A much longer name")) {
		t.Fatal("longer", err)
	}
	// a block added after another one is a brother of it, not a child
	n := 0x14 + 11 + 13
	o, err := Rewrite(d, []Splice{{n - 4, 4, u32(2)}, {n + 7 + 10, 0, block(0x1052, pascal("x"))}, {n + 7 + 10, 0, nil}})
	if err != nil {
		t.Fatal(err)
	}
	if m := findTopBlocks(o); len(m) != 5 || len(m[1].kids) != 1 {
		t.Fatal("added after the last block of a parent: it goes after the parent", len(m))
	}
	if _, err := Rewrite(d, []Splice{{0x14 + 11 + 5, 3, nil}}); err == nil {
		t.Fatal("cut a header")
	}
}
