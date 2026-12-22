package ptx

import (
	"encoding/binary"
	"regexp"
	"testing"
)

// The model is shared with everybody: its buses have plain names, and the computers it lists are made up.
func TestModelIsPlain(t *testing.T) {
	s, err := openSession(modelSession)
	if err != nil {
		t.Fatal(err)
	}
	plain := regexp.MustCompile(`^((Bus|Out|Output|In|Input|Insert) )?\d+(-\d+)?$`)
	names, computers := 0, 0
	var walk func(n *tnode)
	walk = func(n *tnode) {
		at := map[uint16]int{0x2602: 2, 0x1021: 2, 0x2600: 24}[n.ct]
		if at > 0 {
			d := n.data[0]
			l := int(binary.LittleEndian.Uint32(d[at:]))
			if v := string(d[at+4 : at+4+l]); !plain.MatchString(v) {
				t.Errorf("%x: %q", n.ct, v)
			}
			names++
		}
		if n.ct == 0x2600 {
			a := 2
			if n.data[0][6] == 0 && n.data[0][7] == 0 {
				a = 0
			}
			if n.data[0][a] != 0x02 { // a number no maker of hardware uses
				t.Errorf("a real computer: %x", n.data[0][a:a+6])
			}
			computers++
		}
		for _, k := range n.kids {
			walk(k)
		}
	}
	for _, n := range s.top {
		walk(n)
	}
	if names < 100 || computers == 0 {
		t.Fatal("nothing was looked at", names, computers)
	}
}
