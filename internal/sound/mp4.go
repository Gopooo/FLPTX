package sound

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/gen2brain/aac"

	"github.com/alengaa/ptx-to-flp/internal/mp3"
	"github.com/alengaa/ptx-to-flp/internal/sound/alac"
)

type box struct {
	kind string
	at   int // of the box in the file
	body []byte
}

func boxes(b []byte, at int) (l []box) {
	for i := 0; i+8 <= len(b); {
		n, h := int(binary.BigEndian.Uint32(b[i:])), 8
		if n == 1 && i+16 <= len(b) {
			n, h = int(binary.BigEndian.Uint64(b[i+8:])), 16
		}
		if n == 0 || n > len(b)-i { // up to the end; a recording that was cut short
			n = len(b) - i
		}
		if n < h {
			break
		}
		l = append(l, box{string(b[i+4 : i+8]), at + i, b[i+h : i+n]})
		i += n
	}
	return l
}

func inside(b []byte, path ...string) []byte {
	for _, p := range path {
		var next []byte
		for _, x := range boxes(b, 0) {
			if x.kind == p {
				next = x.body
				break
			}
		}
		if next == nil {
			return nil
		}
		b = next
	}
	return b
}

type table []byte

func (t table) u32(i int) int {
	if i < 0 || i+4 > len(t) {
		return 0
	}
	return int(binary.BigEndian.Uint32(t[i:]))
}

// readMP4 reads the first sound track of an MP4 or M4A file: AAC or Apple Lossless.
func readMP4(path string) (*mp3.Decoded, string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, "M4A", err
	}
	top := boxes(b, 0)
	var moov []byte
	for _, x := range top {
		if x.kind == "moov" {
			moov = x.body
		}
	}
	if moov == nil {
		return nil, "M4A", errors.New("the recording was not finished: its index is missing")
	}
	var trak []byte
	for _, x := range boxes(moov, 0) {
		if h := inside(x.body, "mdia", "hdlr"); x.kind == "trak" && len(h) >= 12 && string(h[8:12]) == "soun" {
			trak = x.body
			break
		}
	}
	if trak == nil {
		return nil, "M4A", errors.New("there is no sound in the file")
	}
	id := table(inside(trak, "tkhd")).u32(12)
	if h := inside(trak, "tkhd"); len(h) > 0 && h[0] == 1 {
		id = table(h).u32(20)
	}
	stbl := inside(trak, "mdia", "minf", "stbl")
	packets := mp4Packets(b, stbl)
	if len(packets) == 0 {
		packets = mp4Fragments(b, top, moov, id)
	}
	stsd := inside(stbl, "stsd")
	if len(stsd) < 8 {
		return nil, "M4A", errors.New("the file does not say how its sound is coded")
	}
	entry := boxes(stsd[8:], 0)
	if len(entry) == 0 || len(entry[0].body) < 28 {
		return nil, "M4A", errors.New("the file does not say how its sound is coded")
	}
	e := entry[0]
	skip := 28
	if v := binary.BigEndian.Uint16(e.body[8:]); v == 1 { // the QuickTime form
		skip += 16
	} else if v == 2 {
		skip += 36
	}
	if skip > len(e.body) {
		return nil, "M4A", errors.New("the file does not say how its sound is coded")
	}
	more := e.body[skip:]
	d := &mp3.Decoded{}
	switch e.kind {
	case "mp4a":
		es := inside(more, "esds")
		if es == nil {
			es = inside(more, "wave", "esds")
		}
		c, err := aac.ParseConfig(audioConfig(es))
		if err != nil {
			return nil, "M4A", err
		}
		dec, err := aac.NewDecoder(c)
		if err != nil {
			return nil, "M4A", err
		}
		bad := 0
		for _, p := range packets {
			n := len(d.Data)
			if d.Data, err = dec.Decode(d.Data, p); err != nil { // as long as the others, silent
				bad++
				c := dec.Config()
				f := c.FrameLength
				if c.SBR {
					f *= 2
				}
				d.Data = append(d.Data[:n], make([]float32, f*c.Channels)...)
			}
		}
		if len(packets) == 0 || bad > len(packets)/2 {
			return nil, "M4A", errors.New("the sound could not be decoded")
		}
		c = dec.Config()
		if d.Rate, d.Channels = c.SampleRate, c.Channels; c.SBR {
			d.Rate = c.ExtSampleRate
		}
	case "alac":
		x := inside(more, "alac")
		if len(x) < 4 {
			return nil, "M4A", errors.New("the file does not say how its sound is coded")
		}
		dec, rate, ch, bits, err := alac.New(x[4:])
		if err != nil {
			return nil, "M4A", err
		}
		d.Rate, d.Channels = rate, ch
		for i, p := range packets {
			o := dec.Decode(p)
			if o == nil {
				return nil, "M4A", fmt.Errorf("the sound is damaged at packet %d", i)
			}
			for k := 0; k+bits/8 <= len(o); k += bits / 8 {
				if bits == 16 {
					d.Data = append(d.Data, float32(int16(binary.LittleEndian.Uint16(o[k:])))/(1<<15))
				} else {
					d.Data = append(d.Data, float32(int32(uint32(o[k])<<8|uint32(o[k+1])<<16|uint32(o[k+2])<<24))/(1<<31))
				}
			}
		}
	default:
		return nil, "M4A", fmt.Errorf("sound coded as %q cannot be read, convert it to WAV", e.kind)
	}
	// where the sound starts and ends in what was decoded
	total := len(d.Data) / max(d.Channels, 1)
	d.Last = total
	mdhd, mvhd := table(inside(trak, "mdia", "mdhd")), table(inside(moov, "mvhd"))
	scale := func(t table) int {
		if len(t) > 0 && t[0] == 1 {
			return t.u32(20)
		}
		return t.u32(12)
	}
	media, movie := scale(mdhd), scale(mvhd)
	if el := table(inside(trak, "edts", "elst")); len(el) >= 20 && media > 0 && movie > 0 {
		w := 12
		if el[0] == 1 {
			w = 20
		}
		for i := 0; i < el.u32(4) && 8+(i+1)*w <= len(el); i++ {
			r := el[8+i*w:]
			length, from := r.u32(0), int(int32(r.u32(4)))
			if w == 20 {
				length, from = r.u32(0)<<32|r.u32(4), int(int32(r.u32(8)))<<32|r.u32(12)
			}
			if from < 0 { // silence before the sound
				continue
			}
			first := int(int64(from) * int64(d.Rate) / int64(media))
			if first < total {
				d.First = first
				if n := int(int64(length) * int64(d.Rate) / int64(movie)); n > 0 {
					d.Last = min(total, first+n)
				}
			}
			break
		}
	}
	if d.First > 0 || d.Last < total {
		d.Cuts = append(d.Cuts, mp3.Cut{First: d.First, Last: d.Last, Why: "as the file says"})
	}
	if e.kind == "mp4a" {
		if from, n := smpb(moov); from > 0 && from < total {
			c := mp3.Cut{First: from, Last: total, Why: "as its iTunes note says"}
			if n > 0 {
				c.Last = min(total, from+n)
			}
			d.Cuts = append(d.Cuts, c)
		}
		if d.First > 0 { // its start, but not its end
			d.Cuts = append(d.Cuts, mp3.Cut{First: d.First, Last: total, Why: "as the file says, to the end"})
		}
		for _, n := range []int{2112, 1024} { // what encoders add when the file does not say: Apple, others
			if n < total {
				d.Cuts = append(d.Cuts, mp3.Cut{First: n, Last: total, Why: fmt.Sprintf("without the first %d samples of the encoder", n)})
			}
		}
	}
	d.Cuts = append(d.Cuts, mp3.Cut{Last: total, Why: "all of it"})
	return d, "M4A", nil
}

// smpb reads the note iTunes and iPhones leave in a file: the silence before the sound, and its length.
func smpb(moov []byte) (first, length int) {
	i := bytes.Index(moov, []byte("iTunSMPB"))
	if i < 0 {
		return 0, 0
	}
	rest := moov[i:min(len(moov), i+260)]
	k := bytes.Index(rest, []byte("data"))
	if k < 0 || k+12 > len(rest) {
		return 0, 0
	}
	f := strings.Fields(string(rest[k+12:]))
	if len(f) < 4 {
		return 0, 0
	}
	a, e1 := strconv.ParseInt(f[1], 16, 64)
	n, e2 := strconv.ParseInt(f[3], 16, 64)
	if e1 != nil || e2 != nil || a < 0 || n < 0 || a > 1<<20 || n > 1<<40 {
		return 0, 0
	}
	return int(a), int(n)
}

// audioConfig finds the settings of the AAC decoder in an esds box.
func audioConfig(b []byte) []byte {
	if len(b) < 4 {
		return nil
	}
	b = b[4:]
	for len(b) >= 2 {
		tag, n, i := b[0], 0, 1
		for i < len(b) {
			c := b[i]
			i++
			n = n<<7 | int(c&0x7f)
			if c&0x80 == 0 {
				break
			}
		}
		body := b[i:min(len(b), i+n)]
		switch tag {
		case 3:
			if len(body) < 3 {
				return nil
			}
			f, s := body[2], 3
			if f&0x80 != 0 {
				s += 2
			}
			if f&0x40 != 0 && s < len(body) {
				s += 1 + int(body[s])
			}
			if f&0x20 != 0 {
				s += 2
			}
			b = body[min(s, len(body)):]
		case 4:
			b = body[min(13, len(body)):]
		case 5:
			return body
		default:
			b = b[i+len(body):]
		}
	}
	return nil
}

// mp4Packets lists the packets of a track from its tables.
func mp4Packets(b, stbl []byte) (l [][]byte) {
	size, chunk := table(inside(stbl, "stsz")), table(inside(stbl, "stsc"))
	co, wide := table(inside(stbl, "stco")), false
	if co == nil {
		co, wide = table(inside(stbl, "co64")), true
	}
	n, k, run := size.u32(8), 0, 0
	for c := 1; c <= co.u32(4) && k < n; c++ {
		for run+1 < chunk.u32(4) && chunk.u32(8+12*(run+1)) <= c {
			run++
		}
		at := co.u32(8 + 4*(c-1))
		if wide {
			at = co.u32(8+8*(c-1))<<32 | co.u32(12+8*(c-1))
		}
		for i := chunk.u32(12 + 12*run); i > 0 && k < n; i-- {
			s := size.u32(4)
			if s == 0 {
				s = size.u32(12 + 4*k)
			}
			if at < 0 || at+s > len(b) {
				return l
			}
			l = append(l, b[at:at+s])
			at += s
			k++
		}
	}
	return l
}

// mp4Fragments lists the packets of a track that was written piece by piece.
func mp4Fragments(b []byte, top []box, moov []byte, id int) (l [][]byte) {
	usual := 0
	for _, x := range boxes(inside(moov, "mvex"), 0) {
		if t := table(x.body); x.kind == "trex" && t.u32(4) == id {
			usual = t.u32(16)
		}
	}
	for _, m := range top {
		if m.kind != "moof" {
			continue
		}
		for _, f := range boxes(m.body, 0) {
			h := table(inside(f.body, "tfhd"))
			if f.kind != "traf" || h.u32(4) != id {
				continue
			}
			flags, i, base, each := h.u32(0)&0xffffff, 8, m.at, usual
			if flags&1 != 0 {
				base = h.u32(i)<<32 | h.u32(i+4)
				i += 8
			}
			if flags&2 != 0 {
				i += 4
			}
			if flags&8 != 0 {
				i += 4
			}
			if flags&16 != 0 {
				each = h.u32(i)
			}
			at := base
			for _, x := range boxes(f.body, 0) {
				if x.kind != "trun" {
					continue
				}
				t := table(x.body)
				fl, n, k := t.u32(0)&0xffffff, t.u32(4), 8
				if fl&1 != 0 {
					at = base + int(int32(t.u32(k)))
					k += 4
				}
				if fl&4 != 0 {
					k += 4
				}
				for ; n > 0; n-- {
					s := each
					if fl&0x100 != 0 {
						k += 4
					}
					if fl&0x200 != 0 {
						s = t.u32(k)
						k += 4
					}
					if fl&0x400 != 0 {
						k += 4
					}
					if fl&0x800 != 0 {
						k += 4
					}
					if s <= 0 || at < 0 || at+s > len(b) {
						return l
					}
					l = append(l, b[at:at+s])
					at += s
				}
			}
		}
	}
	return l
}
