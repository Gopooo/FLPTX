package flp

import (
	"encoding/binary"
	"testing"
)

// A small project: a pattern that two channels play, placed twice, then once more in Sequence for each of them.
func TestSequence(t *testing.T) {
	le := binary.LittleEndian
	var data []byte
	ev := func(id byte, d ...byte) {
		data = append(data, id)
		if id >= 192 {
			n := len(d)
			for ; n > 127; n >>= 7 {
				data = append(data, byte(n&127)|128)
			}
			data = append(data, byte(n))
		}
		data = append(data, d...)
	}
	note := func(at uint32, ch uint16) []byte {
		n := make([]byte, 24)
		le.PutUint32(n, at)
		le.PutUint16(n[6:], ch)
		le.PutUint32(n[8:], 24)
		n[12], n[16], n[20], n[21] = 60, 120, 64, 100
		return n
	}
	item := func(at uint32) []byte {
		d := make([]byte, 60)
		le.PutUint32(d, at)
		le.PutUint16(d[4:], 20480)
		le.PutUint16(d[6:], 20481)
		le.PutUint32(d[8:], 384)
		le.PutUint16(d[12:], 499)
		le.PutUint32(d[24:], 0xffffffff)
		le.PutUint32(d[28:], 0xffffffff)
		return d
	}
	ev(199, []byte("24.1.2.1\x00")...)
	ev(156, le.AppendUint32(nil, 120000)...)
	ev(65, 1, 0)
	ev(224, append(append(note(0, 0), note(96, 1)...), note(192, 0)...)...)
	for ch := byte(0); ch < 2; ch++ {
		ev(64, ch, 0)
		ev(21, 0)
		ev(0, 1)
	}
	ev(99, 0, 0)
	ev(233, append(item(0), item(768)...)...)
	ev(100, 0, 0)
	b := append([]byte("FLhd\x06\x00\x00\x00\x00\x00\x02\x00\x60\x00FLdt"), le.AppendUint32(nil, uint32(len(data)))...)
	b = append(b, data...)
	p, err := ReadProject(b)
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.Sequence(b, []Segment{{Channel: 0}, {Channel: 1}}, 2000, true)
	if err != nil {
		t.Fatal(err)
	}
	q, err := ReadProject(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(q.Pats) != 4 || int(le.Uint32(s[18:])) != len(s)-22 {
		t.Fatalf("%+v", q.Pats)
	}
	for i, x := range q.Pats {
		ch := i / 2
		if x.Start != []int{0, 768, 2000, 2768}[i] || len(q.Notes[x.Pattern]) != 2-ch || q.Notes[x.Pattern][0].Channel != ch {
			t.Errorf("%d: %+v %+v", i, x, q.Notes[x.Pattern])
		}
	}
}
