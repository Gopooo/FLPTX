package flp

import (
	"encoding/binary"
	"errors"
	"math"
	"sort"
	"strings"
	"unicode/utf16"
)

// Project is what FLPTX reads from an FL Studio project: its audio clips and where they play.
type Project struct {
	Version       string
	BPM           float64
	PPQ           int
	Channels      map[int]*Channel
	Inserts       map[int]Insert // mixer tracks whose level is not the default, and all that have a name
	Tracks        map[int]PlaylistTrack
	Items         []Item
	PatNames      map[int]string
	autoRaw       []int          // the automation clips
	arr, itemSize int            // the arrangement that is read, the size of its items
	Patterns      int            // pattern clips in the playlist: notes, which hold no sound
	Notes         map[int][]Note // by pattern
	Pats          []Pat          // the pattern clips, by start
	Autos         int            // automation clips in the playlist
	Markers       int
	Sends         int // mixer tracks that go to another one than the master
	MoreArr       int // other arrangements that hold clips, not read
}

// Channel is a channel of the rack.
type Channel struct {
	Name, Sample string
	Kind         int // 4 for audio clips
	Off          bool
	DB, Pan      float64 // Pan from -1 to 1
	Insert       int
	Stretched    bool // played at another speed or pitch
	Time         Stretch
	// for a channel that plays notes
	Plugin     string // the instrument; "" for a sample
	Root       int    // the key the sample plays at its own pitch
	Cents      int
	Cut, CutBy int  // groups: a note stops those that are cut by its group
	Mono       bool // one note at a time
	Env        Envelope
	Odd        []string // settings FLPTX does not follow
}

// Stretch is how an audio clip is stretched: to Seconds (0: its own length) times Times, moved by Cents. With
// Speed the pitch follows the length, like a tape.
type Stretch struct {
	Seconds, Times, Cents float64
	Speed                 bool
}

// Note is a note of a pattern. Times are ticks.
type Note struct {
	Channel, Key, Start, Length int     // a length of 0 is a step
	Fine                        int     // tenths of a semitone
	Velocity, Pan               float64 // 1 for a new note; -1 to 1
	Slide                       bool
}

// Pat is a pattern clip in the playlist: what starts in From to To of the pattern plays. Times are ticks.
type Pat struct {
	Raw                             int // its place in the project's list
	Pattern, Track, Start, From, To int
	Muted                           bool
}

// Envelope is the volume envelope of a channel, as the project holds it.
type Envelope struct {
	On                                           bool
	Delay, Attack, Hold, Decay, Sustain, Release int
}

// Insert is a mixer track.
type Insert struct {
	Name    string
	DB, Pan float64
	Off     bool
	Effects []Effect
}

// Effect is a plug-in of a mixer track.
type Effect struct {
	Name string
	Off  bool
	slot int
}

// PlaylistTrack is a line of the playlist.
type PlaylistTrack struct {
	Name string
	Off  bool
}

// Item is an audio clip in the playlist. Times are seconds.
type Item struct {
	Raw             int    // its place in the project's list
	Name            string // of a pattern clip
	Channel, Track  int    // the track from 1
	Start, Length   float64
	Offset          float64
	FadeIn, FadeOut float64
	Gain            float64
	Muted           bool
}

// flDB is the opposite of flLevel.
func flDB(v float64) float64 {
	if v <= 0 {
		return -144
	}
	return 20 * math.Log10((math.Exp(flCurve*v/flUnity)-1)/(math.Exp(flCurve)-1))
}

// ReadProject reads an FL Studio project (.flp), version 12 and later.
func ReadProject(b []byte) (*Project, error) {
	if len(b) > 4 && string(b[:2]) == "PK" {
		return nil, errors.New("this is a zipped project: unzip it first")
	}
	head, evs, err := parseFLEvents(b)
	if err != nil {
		return nil, errors.New("this is not an FL Studio project that can be read: " + err.Error())
	}
	le := binary.LittleEndian
	p := &Project{PPQ: int(le.Uint16(head[12:])), Channels: map[int]*Channel{}, Inserts: map[int]Insert{}, Tracks: map[int]PlaylistTrack{}, Notes: map[int][]Note{}, PatNames: map[int]string{}}
	if p.PPQ < 1 {
		return nil, errors.New("this project has no time base")
	}
	text := func(d []byte) string {
		if major(p.Version) >= 12 || p.Version == "" {
			var u []uint16
			for i := 0; i+1 < len(d); i += 2 {
				u = append(u, le.Uint16(d[i:]))
			}
			return strings.TrimRight(string(utf16.Decode(u)), "\x00")
		}
		return strings.TrimRight(string(d), "\x00")
	}
	i32 := func(d []byte, at int) int {
		if at+4 > len(d) {
			return 0
		}
		return int(int32(le.Uint32(d[at:])))
	}
	type arrangement struct {
		items  []byte
		tracks map[int]PlaylistTrack
		marks  int
	}
	var arrs []*arrangement
	current := 0
	var ch *Channel
	insert, inMixer, track := 0, false, 0
	var levels []byte
	names := map[int]string{}
	insertOff := map[int]bool{}
	effects := map[int][]Effect{}
	plugin := ""
	pattern, envelope := 0, 0
	for _, e := range evs {
		d := e.data
		switch e.id {
		case 199:
			p.Version = strings.TrimRight(string(d), "\x00")
			if major(p.Version) < 12 {
				return nil, errors.New("this project was saved by FL Studio " + p.Version + ": open it in a recent FL Studio and save it again")
			}
		case 156:
			p.BPM = float64(le.Uint32(d)) / 1000
		case 64:
			id := int(le.Uint16(d))
			if ch = p.Channels[id]; ch == nil {
				ch = &Channel{Root: 60}
				p.Channels[id] = ch
			}
			envelope = 0
		case 65:
			pattern = int(le.Uint16(d))
		case 193:
			p.PatNames[pattern] = text(d)
		case 224:
			for ; len(d) >= 24; d = d[24:] {
				p.Notes[pattern] = append(p.Notes[pattern], Note{Start: i32(d, 0), Slide: d[4]&8 != 0, Channel: int(le.Uint16(d[6:])), Length: i32(d, 8), Key: int(le.Uint16(d[12:])),
					Fine: int(d[16]) - 120, Pan: float64(int(d[20])-64) / 64, Velocity: float64(d[21]) / 100})
			}
		case 135:
			if ch != nil {
				ch.Root = i32(d, 0)
			}
		case 132:
			if ch != nil {
				ch.Cut, ch.CutBy = int(le.Uint16(d)), int(le.Uint16(d[2:]))
			}
		case 218: // five of them, the second is the volume
			if envelope++; ch != nil && len(d) >= 36 && i32(d, 4) != 0 {
				if envelope == 2 {
					ch.Env = Envelope{On: true, Delay: i32(d, 8), Attack: i32(d, 12), Hold: i32(d, 16), Decay: i32(d, 20), Sustain: i32(d, 24), Release: i32(d, 28)}
				} else {
					ch.Odd = append(ch.Odd, "an envelope other than the volume")
				}
			}
		case 221:
			if ch != nil && len(d) >= 9 {
				ch.Mono = d[8]&1 != 0 || i32(d, 0) == 1
			}
		case 71, 74, 75, 76, 83, 87:
			if v := int(le.Uint16(d)); ch != nil && !inMixer && v != 0 && !(e.id == 71 && v >= 1024) {
				ch.Odd = append(ch.Odd, map[byte]string{71: "filter", 74: "boost", 75: "fade out", 76: "fade in", 83: "filter", 87: "time shift"}[e.id])
			}
		case 21:
			if ch != nil {
				ch.Kind = int(d[0])
			}
		case 0:
			if ch != nil {
				ch.Off = d[0] == 0
			}
		case 22:
			if ch != nil {
				ch.Insert = int(int8(d[0]))
			}
		case 196:
			if ch != nil {
				ch.Sample = text(d)
			}
		case 203:
			if ch != nil && !inMixer {
				ch.Name = text(d)
			}
			if s := text(d); plugin != "" && s != "" {
				plugin = s // the name it goes by, rather than the wrapper's
			}
		case 219:
			if ch != nil && len(d) >= 8 {
				ch.Pan = float64(i32(d, 0)-6400) / 6400
				ch.DB = math.Max(-144, flDB(float64(i32(d, 4)))-flDB(10000)) // from 10000 (-5.2 dB), where FL puts a new channel
				ch.Cents = i32(d, 8)
				ch.Stretched = ch.Stretched || i32(d, 8) != 0
			}
		case 215: // time, pitch and speed of the sample
			if ch != nil && len(d) >= 112 {
				ch.Stretched = ch.Stretched || i32(d, 96) != 0 || i32(d, 100) != 0 || i32(d, 104) != 0
				// the length is in 1/192 of a beat, whatever the project's; the multiplier is a logarithm
				ch.Time = Stretch{Seconds: float64(i32(d, 96)) / 192, Cents: float64(i32(d, 100)), Times: math.Exp2(float64(i32(d, 104)) / 10000)}
				if len(d) >= 112 {
					ch.Time.Speed = i32(d, 108) == 0
				}
			}
		case 99:
			arrs = append(arrs, &arrangement{tracks: map[int]PlaylistTrack{}})
			track, ch = 0, nil
		case 100:
			current = int(le.Uint16(d))
		case 233:
			if len(arrs) == 0 {
				arrs = append(arrs, &arrangement{tracks: map[int]PlaylistTrack{}})
			}
			arrs[len(arrs)-1].items = d
		case 148:
			if len(arrs) > 0 {
				arrs[len(arrs)-1].marks++
			}
		case 238:
			track++
			if len(arrs) > 0 && len(d) > 12 {
				arrs[len(arrs)-1].tracks[track] = PlaylistTrack{Off: d[12] == 0}
			}
		case 239:
			if len(arrs) > 0 && track > 0 {
				t := arrs[len(arrs)-1].tracks[track]
				t.Name = text(d)
				arrs[len(arrs)-1].tracks[track] = t
			}
		case 236: // one per mixer track, before what it holds
			if !inMixer {
				insert, inMixer = 0, true
			}
			if len(d) >= 8 {
				insertOff[insert] = i32(d, 4)&8 == 0
			}
			ch = nil
		case 204:
			if inMixer {
				names[insert] = text(d)
			}
		case 201:
			plugin = ""
			if ch != nil && !inMixer {
				ch.Plugin = text(d)
			}
			if inMixer {
				if plugin = text(d); plugin == "" {
					plugin = "?"
				}
			}
		case 98:
			if plugin != "" {
				effects[insert] = append(effects[insert], Effect{Name: plugin, slot: int(le.Uint16(d))})
				plugin = ""
			}
		case 147:
			if inMixer {
				insert++
			}
		case 225:
			levels = d
		case 235: // one byte a mixer track: 1 where this one goes
			for t, on := range d {
				if inMixer && on == 1 && t > 0 && t != insert && insert > 0 && t < flCurrent {
					p.Sends++
				}
			}
		}
	}
	if p.BPM <= 0 {
		return nil, errors.New("this project has no tempo")
	}
	for _, c := range p.Channels {
		c.Time.Seconds *= 60 / p.BPM // it was in beats
	}
	for i := 0; i+12 <= len(levels); i += 12 { // u32, u8 kind, u8, u16 mixer track<<6 | slot, i32 value
		in, v := int(le.Uint16(levels[i+6:])>>6)&0x7f, i32(levels, i+8)
		x, ok := p.Inserts[in]
		if !ok {
			x = Insert{}
		}
		switch levels[i+4] {
		case 0: // a slot is switched on or off
			for k := range effects[in] {
				if fx := &effects[in][k]; fx.slot == int(levels[i+6]&63) {
					fx.Off = v == 0
				}
			}
			continue
		case 192:
			x.DB = flDB(float64(v))
		case 193:
			x.Pan = float64(v) / 6400
		default:
			continue
		}
		p.Inserts[in] = x
	}
	for in := 0; in < flInserts; in++ {
		x := p.Inserts[in]
		x.Name, x.Off, x.Effects = names[in], insertOff[in], effects[in]
		p.Inserts[in] = x
	}

	pick := -1
	if current < len(arrs) && len(arrs[current].items) > 0 {
		pick = current
	}
	for i, a := range arrs {
		if len(a.items) == 0 {
			continue
		}
		if pick < 0 {
			pick = i
		} else if i != pick {
			p.MoreArr++
		}
	}
	if pick < 0 {
		return p, nil
	}
	a := arrs[pick]
	p.Tracks, p.Markers = a.tracks, a.marks
	size := 0
	for _, n := range []int{legacyItem, fl21Item, 80, 88} { // the size of an item grew over the versions
		if len(a.items)%n != 0 {
			continue
		}
		ok := true
		for i := 0; i < len(a.items); i += n {
			ok = ok && le.Uint16(a.items[i+4:]) == 20480 && le.Uint16(a.items[i+12:]) < 1000
		}
		if ok {
			size = n
			break
		}
	}
	if size == 0 {
		return nil, errors.New("the playlist of this version of FL Studio (" + p.Version + ") cannot be read yet")
	}
	p.arr, p.itemSize = pick, size
	lanes := 500
	sec := 60 / p.BPM / float64(p.PPQ)
	for i := 0; i < len(a.items); i += size {
		d := a.items[i : i+size]
		id := int(le.Uint16(d[6:]))
		if id > 20480 {
			p.Patterns++
			t := Pat{Raw: i / size, Pattern: id - 20480, Track: lanes - int(le.Uint16(d[12:])), Start: i32(d, 0), From: i32(d, 24), To: i32(d, 28), Muted: le.Uint16(d[18:])&flItemMuted != 0}
			if t.From < 0 {
				t.From = 0
			}
			if n := t.From + i32(d, 8); t.To < 0 || t.To > n || t.To <= t.From {
				t.To = n
			}
			p.Pats = append(p.Pats, t)
			continue
		}
		c := p.Channels[id]
		if c == nil {
			continue
		}
		if c.Kind != 4 || c.Sample == "" {
			p.Autos++
			p.autoRaw = append(p.autoRaw, i/size)
			continue
		}
		it := Item{Raw: i / size, Channel: id, Track: lanes - int(le.Uint16(d[12:])), Start: float64(le.Uint32(d)) * sec, Length: float64(le.Uint32(d[8:])) * sec, Gain: 1,
			Muted: le.Uint16(d[18:])&flItemMuted != 0}
		if v := float64(math.Float32frombits(le.Uint32(d[24:]))); v > 0 && v < 1e8 {
			it.Offset = v / 1000
		}
		if size >= fl21Item {
			f := func(at int) float64 {
				v := float64(math.Float32frombits(le.Uint32(d[at:])))
				if v > 0 && v < 1e7 {
					return v
				}
				return 0
			}
			it.FadeIn, it.FadeOut = f(36)/1000, f(44)/1000
			if g := f(56); g > 0 {
				it.Gain = g
			}
		}
		p.Items = append(p.Items, it)
	}
	sort.SliceStable(p.Pats, func(i, j int) bool { return p.Pats[i].Start < p.Pats[j].Start })
	sort.SliceStable(p.Items, func(i, j int) bool {
		if p.Items[i].Track != p.Items[j].Track {
			return p.Items[i].Track < p.Items[j].Track
		}
		return p.Items[i].Start < p.Items[j].Start
	})
	return p, nil
}

func major(v string) int {
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// ChannelDB is the level of a new channel (10000).
var ChannelDB = flDB(10000)
