package flp

import (
	"encoding/binary"
	"errors"
)

// Segment is something to play alone: what one channel plays from notes, or some audio clips.
type Segment struct {
	Channel int   // -1 for audio clips
	Items   []int // Raw of the audio clips
}

// Sequence changes the project so that FL Studio plays the segments one after the other, each at step ticks from
// the one before, all in one export. With dry the effects are off and the channels and the mixer are at the levels
// of a new project; without, only the effects of the master are off. project is what p was read from.
func (p *Project) Sequence(project []byte, segs []Segment, step int, dry bool) ([]byte, error) {
	b := append([]byte(nil), project...)
	head, evs, err := parseFLEvents(b) // the data of the events is in b
	if err != nil {
		return nil, err
	}
	if p.itemSize == 0 {
		return nil, errors.New("the project has no playlist")
	}
	le := binary.LittleEndian
	plays := map[int]bool{} // the channels that play notes here
	for _, s := range segs {
		if s.Channel >= 0 {
			plays[s.Channel] = true
		}
	}

	// the playlist, once for each segment; a pattern that several channels play is copied for each of them
	var list []byte
	n := 0
	for _, e := range evs {
		if e.id == 233 {
			if n == p.arr {
				list = e.data
			}
			n++
		}
	}
	size := p.itemSize
	if len(list) == 0 || len(list)%size != 0 {
		return nil, errors.New("the playlist was not found")
	}
	notes, last := map[int][]byte{}, 0
	pattern := 0
	for _, e := range evs {
		switch e.id {
		case 65:
			pattern = int(le.Uint16(e.data))
			last = max(last, pattern)
		case 224:
			notes[pattern] = append(notes[pattern], e.data...)
		}
	}
	type part struct{ pattern, channel int }
	copies := map[part]int{}
	var made []flEv
	alone := func(pattern, channel int) (int, bool) {
		k := part{pattern, channel}
		if v, ok := copies[k]; ok {
			return v, v > 0
		}
		var own []byte
		d := notes[pattern]
		for i := 0; i+24 <= len(d); i += 24 {
			if int(le.Uint16(d[i+6:])) == channel {
				own = append(own, d[i:i+24]...)
			}
		}
		switch {
		case len(own) == 0:
			copies[k] = 0
		case len(own) == len(d):
			copies[k] = pattern
		default:
			last++
			copies[k] = last
			made = append(made, flEv{65, le.AppendUint16(nil, uint16(last))}, flEv{224, own})
		}
		return copies[k], copies[k] > 0
	}
	var out []byte
	id := uint32(1)
	put := func(raw, shift, pattern int) []byte {
		c := append([]byte(nil), list[raw*size:(raw+1)*size]...)
		le.PutUint32(c, le.Uint32(c)+uint32(shift))
		if pattern > 0 {
			le.PutUint16(c[6:], uint16(20480+pattern))
		}
		if size >= 60 { // each clip has a number of its own
			le.PutUint32(c[32:], id)
			id++
		}
		out = append(out, c...)
		return out[len(out)-size:]
	}
	for i, s := range segs {
		shift := i * step
		for _, raw := range p.autoRaw {
			put(raw, shift, 0)
		}
		if s.Channel < 0 {
			for _, raw := range s.Items {
				put(raw, shift, 0)
			}
			continue
		}
		for _, t := range p.Pats {
			if t.Muted || p.Tracks[t.Track].Off {
				continue
			}
			if v, ok := alone(t.Pattern, s.Channel); ok {
				put(t.Raw, shift, v)
			}
		}
	}
	if last > 999 {
		return nil, errors.New("the project has too many patterns")
	}

	ch, mixer := -1, false
	kind := map[int]byte{}
	for _, e := range evs { // the kind of a channel may come after its switch
		switch e.id {
		case 64:
			ch = int(le.Uint16(e.data))
		case 98, 99, 236:
			ch = -1
		case 21:
			if ch >= 0 {
				kind[ch] = e.data[0]
			}
		}
	}
	data := []byte{}
	write := func(e flEv) {
		data = append(data, e.id)
		if e.id >= 192 {
			n := len(e.data)
			for ; n > 127; n >>= 7 {
				data = append(data, byte(n&127)|128)
			}
			data = append(data, byte(n))
		}
		data = append(data, e.data...)
	}
	ch, n = -1, 0
	first := true
	for _, e := range evs {
		d := e.data
		switch e.id {
		case 64:
			ch = int(le.Uint16(d))
		case 98, 99:
			ch = -1
		case 236:
			ch, mixer = -1, true
			if dry && len(d) >= 8 { // a mixer track that is off would be silent
				d[4] |= 8
			}
		case 65:
			if first {
				for _, m := range made {
					write(m)
				}
				first = false
			}
		case 0:
			if dry && ch >= 0 && kind[ch] != 5 { // automation stays
				d[0] = 0
				if plays[ch] {
					d[0] = 1
				}
			}
		case 219:
			if dry && ch >= 0 && plays[ch] && len(d) >= 8 {
				le.PutUint32(d, 6400)
				le.PutUint32(d[4:], 10000)
			}
		case 225:
			for i := 0; mixer && i+12 <= len(d); i += 12 {
				master := le.Uint16(d[i+6:])>>6&0x7f == 0
				switch d[i+4] {
				case 0:
					if dry || master {
						le.PutUint32(d[i+8:], 0)
					}
				case 193:
					if dry {
						le.PutUint32(d[i+8:], 0)
					}
				case 192:
					if dry || master {
						le.PutUint32(d[i+8:], 12800)
					}
				}
			}
		case 100:
			if n > 0 && len(d) >= 2 {
				le.PutUint16(d, uint16(p.arr))
			}
		case 233:
			if n == p.arr {
				e.data = out
			}
			n++
		}
		write(e)
	}
	res := append(append([]byte(nil), head...), data...)
	le.PutUint32(res[18:], uint32(len(data)))
	return res, nil
}
