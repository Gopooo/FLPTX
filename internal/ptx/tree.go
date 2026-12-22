package ptx

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// tnode is a block that can be changed: bytes, a block inside, bytes, ...; there is one data more than kids.
type tnode struct {
	bt, ct uint16
	data   [][]byte
	kids   []*tnode
}

func newTree(d []byte, b *pblock) *tnode {
	real := b.kids[:0:0] // a type or a size that happens to hold 0x5a is not a block
	for _, k := range b.kids {
		if k.off-7 >= b.off+2 && k.size >= 2 {
			real = append(real, k)
		}
	}
	b.kids = real
	n := &tnode{bt: b.bt, ct: b.ct}
	at := b.off + 2
	for _, k := range b.kids {
		n.data = append(n.data, append([]byte(nil), d[at:k.off-7]...))
		n.kids = append(n.kids, newTree(d, k))
		at = k.off + k.size
	}
	n.data = append(n.data, append([]byte(nil), d[at:b.off+b.size]...))
	return n
}

func (n *tnode) size() int {
	s := 2
	for _, x := range n.data {
		s += len(x)
	}
	for _, k := range n.kids {
		s += k.size() + 7
	}
	return s
}

// write appends the block to out and notes where every block starts.
func (n *tnode) write(out []byte, at map[*tnode]int) []byte {
	at[n] = len(out)
	out = binary.LittleEndian.AppendUint16(append(out, 0x5a), n.bt)
	out = binary.LittleEndian.AppendUint32(out, uint32(n.size()))
	out = binary.LittleEndian.AppendUint16(out, n.ct)
	for i, x := range n.data {
		out = append(out, x...)
		if i < len(n.kids) {
			out = n.kids[i].write(out, at)
		}
	}
	return out
}

func (n *tnode) clone() *tnode {
	c := &tnode{bt: n.bt, ct: n.ct}
	for _, x := range n.data {
		c.data = append(c.data, append([]byte(nil), x...))
	}
	for _, k := range n.kids {
		c.kids = append(c.kids, k.clone())
	}
	return c
}

// find returns the first block of a type at or under n.
func (n *tnode) find(ct uint16) *tnode {
	if n.ct == ct {
		return n
	}
	for _, k := range n.kids {
		if f := k.find(ct); f != nil {
			return f
		}
	}
	return nil
}

// of returns the blocks of a type right inside n.
func (n *tnode) of(ct uint16) []*tnode {
	var out []*tnode
	for _, k := range n.kids {
		if k.ct == ct {
			out = append(out, k)
		}
	}
	return out
}

// list makes n a counted list: its number of blocks, the blocks.
func (n *tnode) list(kids []*tnode) {
	n.kids, n.data = kids, [][]byte{binary.LittleEndian.AppendUint32(nil, uint32(len(kids)))}
	for range kids {
		n.data = append(n.data, nil)
	}
}

type ixLevel struct {
	ct   uint16
	in   *tnode // the block around, nil at the top
	flag uint32 // 1: the items are the block and those inside; n<<8: the nth list or block of that kind
	x    byte
}

type ixEntry struct {
	path  []ixLevel
	items [][]*tnode
}

// session is a whole decrypted file as a tree.
type session struct {
	head []byte // 0x14 bytes
	top  []*tnode
	ix   []ixEntry
}

func openSession(d []byte) (*session, error) {
	bs := findTopBlocks(d)
	if len(bs) < 3 || bs[len(bs)-1].ct != 2 || rd4(d, 0x1b) != bs[len(bs)-1].off-7 {
		return nil, errors.New("the index of the session was not found")
	}
	s := &session{head: append([]byte(nil), d[:0x14]...)}
	at := map[int]*tnode{}
	var note func(b *pblock, n *tnode)
	note = func(b *pblock, n *tnode) {
		at[b.off-7] = n
		for i, k := range b.kids {
			note(k, n.kids[i])
		}
	}
	for _, b := range bs[1 : len(bs)-1] {
		n := newTree(d, b)
		note(b, n)
		s.top = append(s.top, n)
	}
	last := bs[len(bs)-1]
	if err := eachOffset(d, last.off+2, func(p int) error {
		if at[rd4(d, p)] == nil {
			return fmt.Errorf("the index points at %d, which is not a block", rd4(d, p))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	p := last.off + 2
	u := func() int { p += 4; return rd4(d, p-4) }
	for n := u(); n > 0; n-- {
		var e ixEntry
		for k := u(); k > 0; k-- {
			l := ixLevel{ct: uint16(rd2(d, p)), flag: uint32(rd4(d, p+6)), x: d[p+10]}
			if o := rd4(d, p+2); o != 0xffffffff {
				l.in = at[o]
			}
			e.path = append(e.path, l)
			p += 11
		}
		for k := u(); k > 0; k-- {
			var it []*tnode
			c := rd2(d, p+3)
			p += 5
			for ; c > 0; c-- {
				it = append(it, at[u()])
			}
			e.items = append(e.items, it)
			p += 6
		}
		s.ix = append(s.ix, e)
	}
	return s, nil
}

// bytes writes the session with a new index.
func (s *session) bytes() []byte {
	le := binary.LittleEndian
	at := map[*tnode]int{}
	out := append(append([]byte(nil), s.head...), 0x5a, 1, 0, 4, 0, 0, 0, 0, 0, 0, 0)
	for _, n := range s.top {
		out = n.write(out, at)
	}
	end := len(out)
	le.PutUint32(out[0x1b:], uint32(end))
	b := le.AppendUint32(nil, uint32(len(s.ix)))
	for _, e := range s.ix {
		b = le.AppendUint32(b, uint32(len(e.path)))
		for _, l := range e.path {
			o := uint32(0xffffffff)
			if l.in != nil {
				o = uint32(at[l.in])
			}
			b = append(le.AppendUint32(le.AppendUint32(le.AppendUint16(b, l.ct), o), l.flag), l.x)
		}
		b = le.AppendUint32(b, uint32(len(e.items)))
		for _, it := range e.items {
			b = le.AppendUint16(le.AppendUint16(append(b, 1), uint16(4*len(it))), uint16(len(it)))
			for _, n := range it {
				b = le.AppendUint32(b, uint32(at[n]))
			}
			b = append(b, 0, 0, 0, 0, 0, 0)
		}
	}
	return (&tnode{bt: 2, ct: 2, data: [][]byte{b}}).write(out, at)
}

func (s *session) block(ct uint16) *tnode {
	for _, n := range s.top {
		if n.ct == ct {
			return n
		}
	}
	return nil
}

// reindex writes the entries of the blocks that hold tracks, clips and disks again, from what is in them.
func (s *session) reindex() error {
	var out []ixEntry
	for _, e := range s.ix {
		l := e.path[0]
		switch {
		case l.ct == 0x2519 || l.ct == 0x2624:
			if len(e.path) > 1 || len(e.items[0]) != 1 {
				continue // written again below
			}
		}
		if len(e.path) == 1 && l.flag == 1 {
			b := s.block(l.ct)
			if b == nil {
				return fmt.Errorf("no block %x", l.ct)
			}
			kids := b.kids
			if l.ct == 0x2519 {
				all := b.of(0x251a)
				kids = all[len(all)/2:] // the second list
			}
			e.items = [][]*tnode{{b}}
			for _, k := range kids {
				e.items = append(e.items, []*tnode{k})
			}
		}
		out = append(out, e)
		if len(e.path) > 1 {
			continue
		}
		b := s.block(l.ct)
		switch l.ct {
		case 0x2519:
			all := b.of(0x251a)
			n := len(all) / 2
			to := func(flag int, items ...*tnode) {
				out = append(out, ixEntry{[]ixLevel{{ct: 0x2519, flag: uint32(flag)}, {ct: items[0].ct, in: b}}, [][]*tnode{items}})
			}
			if n > 0 {
				to(0, all[:n]...)
			}
			for i := 0; i < n; i++ {
				to((i+1)<<8|1, all[n+i])
			}
			for _, k := range b.kids {
				if k.ct == 0x2716 {
					to(n<<8|1, k)
				}
			}
		case 0x2624:
			for i, k := range b.kids {
				v := k.kids[0]
				w := v.find(0x2627)
				if v.ct != 0x261b || w == nil {
					return errors.New("a mixer track is not in the expected form")
				}
				out = append(out, ixEntry{[]ixLevel{{ct: 0x2624, flag: uint32((i+1)<<8 | 1)}, {ct: k.ct, in: b}, {ct: 0x261b, in: k}, {ct: 0x2627, in: v}}, [][]*tnode{{w}}})
			}
		}
	}
	s.ix = out
	return nil
}
