package ptx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sort"
)

// Splice replaces n bytes at offset At of a decrypted session.
type Splice struct {
	At, N int
	With  []byte
}

// Rewrite applies the splices to a decrypted session: the sizes of the blocks around each of them, the pointer
// at the start of the file and the index at its end follow. Splices must not overlap, touch a block's header
// or the index. Bytes added at the very end of a block go after it. The index entries of a removed block are refused.
func Rewrite(d []byte, sp []Splice) ([]byte, error) {
	sp = append([]Splice(nil), sp...)
	sort.SliceStable(sp, func(a, b int) bool { return sp[a].At < sp[b].At })
	top := findTopBlocks(d)
	if len(top) < 3 || top[len(top)-1].ct != 2 || rd4(d, 0x1b) != top[len(top)-1].off-7 {
		return nil, errors.New("the index of the session was not found")
	}
	ix := top[len(top)-1]
	var heads []int // the header of every block
	sizes := map[int]int{}
	var walk func(bs []*pblock)
	walk = func(bs []*pblock) {
		for _, b := range bs {
			h := b.off - 7
			heads = append(heads, h)
			n := b.size
			for _, s := range sp {
				if s.N == 0 && s.At == b.off+b.size {
					continue // added right after this block, not in it
				}
				if s.At >= b.off+2 && s.At+s.N <= b.off+b.size {
					n += len(s.With) - s.N
				} else if s.At < b.off+b.size && s.At+s.N > h && !(s.At <= h && s.At+s.N >= b.off+b.size) {
					n = -1
					break
				}
			}
			sizes[h] = n
			walk(b.kids)
		}
	}
	walk(top)
	for h, n := range sizes {
		if n < 0 {
			return nil, fmt.Errorf("a change cuts the block at %d", h)
		}
	}
	for i, s := range sp {
		if s.At < 0x1f || s.At+s.N > ix.off-7 || i > 0 && s.At < sp[i-1].At+sp[i-1].N {
			return nil, fmt.Errorf("change at %d not possible", s.At)
		}
	}
	src := append([]byte(nil), d...)
	for h, n := range sizes {
		binary.LittleEndian.PutUint32(src[h+3:], uint32(n))
	}
	var out []byte
	at := 0
	for _, s := range sp {
		out = append(append(out, src[at:s.At]...), s.With...)
		at = s.At + s.N
	}
	out = append(out, src[at:]...)
	moved := map[int]int{}
	for _, h := range heads {
		to, gone := h, false
		for _, s := range sp {
			if s.At+s.N <= h {
				to += len(s.With) - s.N
			} else if s.At <= h {
				gone = true
			}
		}
		if !gone {
			moved[h] = to
		}
	}
	end := moved[ix.off-7]
	binary.LittleEndian.PutUint32(out[0x1b:], uint32(end))
	return out, eachOffset(out, end+9, func(p int) error {
		to, ok := moved[rd4(out, p)]
		if !ok {
			return fmt.Errorf("the index points at %d, which is not a block", rd4(out, p))
		}
		binary.LittleEndian.PutUint32(out[p:], uint32(to))
		return nil
	})
}

// eachOffset calls f with the place of every file offset in the index: u32 entries, each u32 depth then
// {u16 type, u32 parent offset or -1, u32 place in the parent, u8} per level, u32 count, then
// {u8 1, u16 bytes, u16 n, n u32 offsets, 6 zeros} per item.
func eachOffset(d []byte, p int, f func(int) error) error {
	bad := errors.New("the index of the session is not in the expected form")
	need := func(n int) bool { return n >= 0 && p+n <= len(d) }
	if !need(4) {
		return bad
	}
	entries := rd4(d, p)
	p += 4
	for ; entries > 0; entries-- {
		if !need(4) || rd4(d, p) < 1 || rd4(d, p) > 64 {
			return bad
		}
		depth := rd4(d, p)
		p += 4
		for ; depth > 0; depth-- {
			if !need(11) {
				return bad
			}
			if rd4(d, p+2) != 0xffffffff {
				if err := f(p + 2); err != nil {
					return err
				}
			}
			p += 11
		}
		if !need(4) {
			return bad
		}
		items := rd4(d, p)
		p += 4
		for ; items > 0; items-- {
			if !need(5) || d[p] != 1 || rd2(d, p+1) != 4*rd2(d, p+3) || !need(5+rd2(d, p+1)+6) {
				return bad
			}
			n := rd2(d, p+3)
			p += 5
			for ; n > 0; n-- {
				if err := f(p); err != nil {
					return err
				}
				p += 4
			}
			p += 6
		}
	}
	if p != len(d) {
		return bad
	}
	return nil
}

// encryptPTX is the opposite of decryptPTX, which is its own inverse.
func encryptPTX(d []byte) ([]byte, error) { return decryptPTX(d) }

// RewriteFile writes a changed copy of a session. The copy is read back before it is saved.
func RewriteFile(in, out string, changes func(d []byte) ([]Splice, error)) error {
	raw, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	d, err := decryptPTX(raw)
	if err != nil {
		return err
	}
	sp, err := changes(d)
	if err != nil {
		return err
	}
	if d, err = Rewrite(d, sp); err != nil {
		return err
	}
	if _, err = Rewrite(d, nil); err != nil {
		return fmt.Errorf("the new session cannot be read back: %w", err)
	}
	if d, err = encryptPTX(d); err != nil {
		return err
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // never over a session
	if err != nil {
		return err
	}
	if _, err = f.Write(d); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func pascal(s string) []byte {
	return append(binary.LittleEndian.AppendUint32(nil, uint32(len(s))), s...)
}

// RenameTrack changes a track's name everywhere it is written.
func RenameTrack(d []byte, from, to string) ([]Splice, error) {
	var out []Splice
	pat, with := pascal(from), pascal(to)
	for i := 0; ; {
		j := bytes.Index(d[i:], pat)
		if j < 0 {
			break
		}
		out = append(out, Splice{i + j, len(pat), with})
		i += j + len(pat)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no track called %s", from)
	}
	return out, nil
}

// placements returns, for each playlist (one per channel) of a track, its block and its placements on the
// absolute time base.
func placements(d []byte, track string) (lists []*pblock, clips [][]*pblock) {
	for _, m := range findTopBlocks(d) {
		if m.ct != 0x1054 {
			continue
		}
		for _, l := range m.kids {
			if name, _ := readPTString(d, l.off+2); l.ct != 0x1052 || name != track {
				continue
			}
			var c []*pblock
			for _, p := range l.kids {
				if p.ct == 0x1050 && len(p.kids) == 1 && p.kids[0].ct == 0x104F {
					c = append(c, p)
				}
			}
			lists, clips = append(lists, l), append(clips, c)
		}
	}
	return lists, clips
}

func putPos(b []byte, v uint64) {
	for i := 0; i < 5; i++ {
		b[i] = byte(v >> (8 * i))
	}
}

// ShiftClip moves the nth clip of a track, on every channel, or with add puts a second copy of it there.
// Pro Tools keeps the clips of a playlist in the order of time and does not show one that is out of it.
func ShiftClip(d []byte, track string, nth int, by int64, add bool) ([]Splice, error) {
	lists, clips := placements(d, track)
	if len(lists) == 0 {
		return nil, fmt.Errorf("no track called %s", track)
	}
	where := func(p *pblock) int { return p.kids[0].off + 9 }
	var out []Splice
	for i, l := range lists {
		cs := clips[i]
		if nth < 0 || nth >= len(cs) {
			return nil, fmt.Errorf("%s has no clip %d", track, nth)
		}
		p := cs[nth]
		h, e := p.off-7, p.off+p.size
		to := int64(rd5(d, where(p))) + by
		if to < 0 {
			return nil, fmt.Errorf("%s: before the start", track)
		}
		c := append([]byte(nil), d[h:e]...)
		putPos(c[where(p)-h:], uint64(to))
		at := 0 // the clip goes before the first later one
		for at < len(cs) && int64(rd5(d, where(cs[at]))) <= to {
			at++
		}
		spot := cs[len(cs)-1].off + cs[len(cs)-1].size
		if at < len(cs) {
			spot = cs[at].off - 7
		}
		if add {
			_, n := readPTString(d, l.off+2) // the number of placements follows the name
			if rd4(d, n) != len(l.kids) {
				return nil, fmt.Errorf("%s: %d clips announced, %d found", track, rd4(d, n), len(l.kids))
			}
			out = append(out, Splice{n, 4, binary.LittleEndian.AppendUint32(nil, uint32(len(l.kids)+1))}, Splice{spot, 0, c})
		} else if at == nth || at == nth+1 {
			out = append(out, Splice{h, e - h, c})
		} else {
			out = append(out, Splice{h, e - h, nil}, Splice{spot, 0, c})
		}
	}
	return out, nil
}
