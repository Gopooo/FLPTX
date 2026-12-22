package ptx

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"
)

// The model is a session of Pro Tools 12.5 at 48 kHz with one mono track, one stereo track and two files, all of
// it renamed. It is kept decrypted.
//
//go:embed model.bin
var modelSession []byte

// NewSession describes a session to write.
type NewSession struct {
	Name   string
	Folder string // where it will be, such as C:\Songs\Mine; the files are in its Audio Files folder
	BPM    float64
	Files  []NewFile
	Tracks []NewTrack
}

// NewFile is a WAV file in the Audio Files folder.
type NewFile struct {
	Name     string // with its extension
	Rate     int
	Channels int // 1 or 2
	Bits     int
	Frames   int64
	DataAt   int64 // where the samples start in the file
	Time     time.Time
	ID       FileID // the number in the file, see NumberWAV
}

// NewTrack is an audio track.
type NewTrack struct {
	Name    string
	Stereo  bool
	DB, Pan float64 // Pan from -1 to 1, mono tracks only
	Muted   bool
	Clips   []NewClip
}

// NewClip plays Length samples of a file from Offset, at Start.
type NewClip struct {
	Name                  string
	File                  int
	Start, Offset, Length int64
	Muted                 bool
}

// SessionRate is the only sample rate WriteSession knows how to write.
const SessionRate = 48000

type packer struct{ b []byte }

func (p *packer) raw(b ...byte) *packer { p.b = append(p.b, b...); return p }
func (p *packer) u16(v int) *packer     { p.b = binary.LittleEndian.AppendUint16(p.b, uint16(v)); return p }
func (p *packer) u32(v int) *packer     { p.b = binary.LittleEndian.AppendUint32(p.b, uint32(v)); return p }
func (p *packer) str(s string) *packer  { p.b = append(p.b, pascal(s)...); return p }
func (p *packer) num(v int64, n int) *packer {
	for i := 0; i < n; i++ {
		p.b = append(p.b, byte(v>>(8*i)))
	}
	return p
}

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		if b[i] == 0x5a { // starts a block
			b[i] = 0x5b
		}
	}
	return b
}

// id is how Pro Tools marks objects: 2a 00 00 00, a time and a random number.
func id() []byte { return append([]byte{0x2a, 0, 0, 0}, random(8)...) }

func (n *tnode) replace(old, with []byte) {
	for i := range n.data {
		n.data[i] = bytes.ReplaceAll(n.data[i], old, with)
	}
	for _, k := range n.kids {
		k.replace(old, with)
	}
}

func bytesFor(v int64) int {
	n := 0
	for ; v > 0; v >>= 8 {
		n++
	}
	return n
}

func fileTime(t time.Time) int64 { return t.UnixNano()/100 + 116444736000000000 }

func leaf(bt, ct uint16, p *packer) *tnode { return &tnode{bt: bt, ct: ct, data: [][]byte{p.b}} }

// WriteSession writes a new session. The WAV files are not touched. It never replaces a file.
func WriteSession(out string, ns NewSession) error {
	d, err := buildSession(ns)
	if err != nil {
		return err
	}
	if d, err = encryptPTX(d); err != nil {
		return err
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(d); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func buildSession(ns NewSession) ([]byte, error) {
	if len(ns.Tracks) == 0 || len(ns.Tracks) > 1000 || len(ns.Files) == 0 {
		return nil, errors.New("no audio track to write")
	}
	if ns.BPM < 5 || ns.BPM > 500 {
		return nil, fmt.Errorf("%g BPM is out of the range of Pro Tools", ns.BPM)
	}
	for _, f := range ns.Files {
		if f.Rate != SessionRate || f.Channels < 1 || f.Channels > 2 || (f.Bits != 16 && f.Bits != 24 && f.Bits != 32) || f.Frames < 1 {
			return nil, fmt.Errorf("%s: the session takes mono and stereo files at %d Hz", f.Name, SessionRate)
		}
	}
	for _, t := range ns.Tracks {
		for _, c := range t.Clips {
			if c.File < 0 || c.File >= len(ns.Files) || c.Start < 0 || c.Offset < 0 || c.Length < 1 || c.Offset+c.Length > ns.Files[c.File].Frames {
				return nil, fmt.Errorf("the clip %s of %s is not inside its file", c.Name, t.Name)
			}
			if t.Stereo != (ns.Files[c.File].Channels == 2) {
				return nil, fmt.Errorf("%s: a stereo track takes stereo files, a mono track mono ones", t.Name)
			}
		}
	}
	s, err := openSession(modelSession)
	if err != nil {
		return nil, err
	}
	for _, ct := range []uint16{0x0f3d, 0x1004, 0x1015, 0x1054, 0x2067, 0x2519, 0x2624, 0x262a, 0x202b, 0x204b} {
		if s.block(ct) == nil {
			return nil, fmt.Errorf("the model has no block %x", ct)
		}
	}
	folder := strings.FieldsFunc(ns.Folder, func(r rune) bool { return r == '\\' || r == '/' })
	disk := "c:\\"
	if len(folder) > 0 && strings.HasSuffix(folder[0], ":") {
		disk, folder = strings.ToLower(folder[0])+"\\", folder[1:]
	}
	serial := []byte{0, 0, 0, 0}

	// where the session is
	p := (&packer{}).u32(len(folder) + 1).str(disk)
	for _, f := range folder {
		p.str(f)
	}
	s.block(0x2067).replaceOnce([]byte("@PATH@"), p.str(ns.Name+".ptx").b)
	for _, n := range s.top {
		n.replace([]byte("@SESSION-ID@"), id())
	}
	s.block(0x204b).replaceOnce([]byte("@BOUNCE@"), pascal(ns.Name))
	tempo := func(bpm float64) []byte { return binary.LittleEndian.AppendUint64(nil, math.Float64bits(bpm)) }
	maps := 0
	var walk func(n *tnode)
	walk = func(n *tnode) {
		if n.ct == 0x2028 && n.replaceOnce(tempo(120), tempo(ns.BPM)) { // one value from the start
			maps++
		}
		for _, k := range n.kids {
			walk(k)
		}
	}
	for _, n := range s.top {
		walk(n)
	}
	if maps != 2 {
		return nil, fmt.Errorf("the model has %d tempo maps", maps)
	}

	// the disk
	disks := s.block(0x0f3d)
	disks.list([]*tnode{leaf(1, 0x0f3c, (&packer{}).str("Windows").raw(serial...).str(disk))})

	// the files: a tree of folders, then one block each
	files := s.block(0x1004)
	media := files.of(0x1003)[1]
	names := (&packer{}).u32(2 + len(ns.Files) + len(folder))
	root := 1 + len(ns.Files)
	names.raw(1).u32(root + len(folder)).str("Audio Files").u32(0)
	for _, f := range ns.Files {
		names.raw(2).u32(0).str(f.Name).raw([]byte("EVAW")...)
	}
	names.raw(0).u32(-1).str(disk).raw(serial...)
	for i, f := range folder {
		names.raw(1).u32(root + i).str(f).u32(0)
	}
	list := []*tnode{leaf(files.kids[0].bt, 0x103a, names)}
	for i, f := range ns.Files {
		m := media.clone()
		m.data[0] = (&packer{}).u32(1 + i).b
		a, mark := m.find(0x1001), id()
		if f.ID != (FileID{}) {
			mark = f.ID[:]
		}
		a.data[0] = (&packer{}).u32(f.Rate).raw(byte(f.Channels), byte(f.Bits)).num(f.Frames, 8).raw(3, 0, 0, 0, 0).raw(mark...).b
		x := m.find(0x2106).data[0]
		if len(x) != 138 {
			return nil, errors.New("the model's file is not in the expected form")
		}
		t := (&packer{}).num(fileTime(f.Time), 8).b
		copy(x[29:], t)
		copy(x[92:], t)
		binary.LittleEndian.PutUint32(x[39:], uint32(f.DataAt))
		copy(x[122:], random(16))
		list = append(list, m)
	}
	files.kids = list
	files.data = [][]byte{(&packer{}).u32(len(ns.Files)).b}
	for range list {
		files.data = append(files.data, nil)
	}

	// the clips, in alphabetical order as Pro Tools keeps them: each whole file, and each part that is used
	type key struct {
		file, ch int
		off, n   int64
	}
	type region struct {
		key
		name string
	}
	var regions []region
	have := map[key]bool{}
	taken := map[string]int{}
	add := func(as string, file int, off, n int64) {
		f := ns.Files[file]
		k := key{file, 0, off, n}
		if have[k] {
			return
		}
		have[k] = true
		name := f.Name
		if i := strings.LastIndexByte(name, '.'); i > 0 {
			name = name[:i]
		}
		if as != "" {
			name = as
		}
		if off != 0 || n != f.Frames {
			for {
				taken[name]++
				if v := fmt.Sprintf("%s-%02d", name, taken[name]); taken[v] == 0 {
					taken[v], name = 1, v
					break
				}
			}
		}
		if f.Channels == 1 {
			regions = append(regions, region{k, name})
			return
		}
		regions = append(regions, region{k, name + ".L"}, region{key{file, 1, off, n}, name + ".R"})
	}
	for i, f := range ns.Files {
		add("", i, 0, f.Frames)
	}
	for _, t := range ns.Tracks {
		for _, c := range t.Clips {
			add(c.Name, c.File, c.Offset, c.Length)
		}
	}
	sort.SliceStable(regions, func(a, b int) bool { return strings.ToLower(regions[a].name) < strings.ToLower(regions[b].name) })
	index := map[key]int{}
	var defs []*tnode
	for i, r := range regions {
		index[r.key] = i
		whole := byte(1)
		if r.off == 0 && r.n == ns.Files[r.file].Frames {
			whole = 0
		}
		o, n := bytesFor(r.off), bytesFor(r.n)
		in := (&packer{}).str(r.name).raw(whole, byte(o<<4), byte(n<<4), 0, 0).num(r.off, o).num(r.n, n)
		in.raw(0xfe, 0xff, 0, 0, 0, 0, 0xff, 0xff, 4, 0, 4, 0).raw(make([]byte, 21)...).raw(0xff, 0xff, 0xff, 0xff)
		defs = append(defs, &tnode{bt: 2, ct: 0x2629, kids: []*tnode{leaf(1, 0x2628, in)},
			data: [][]byte{nil, (&packer{}).u32(r.file).u16(r.ch).raw(0, 0, 0x80, 0x3f, 0, 0, 0x80, 0x3f, 0, 0, 0, 0, 0, 0, 0, 0, 0xff).b}})
	}
	s.block(0x262a).list(defs)

	// the tracks
	heads := s.block(0x2519)
	strips := s.block(0x2624)
	models := map[bool]*tnode{false: strips.kids[0], true: strips.kids[1]}
	order := (&packer{}).u32(1).raw(0, 0, 0, 0, 0, 0).u32(1).u16(3).u32(len(ns.Tracks))
	var first, second, playlists, channels, mixer []*tnode
	slot, line := 0x15, 0
	members := (&packer{}).u32(len(ns.Tracks))
	for i, t := range ns.Tracks {
		wide, chs := byte(0), 1
		if t.Stereo {
			wide, chs = 1, 2
		}
		uid, mark := random(16), id()
		order.u16(0).str(t.Name).raw(wide, 0).raw(uid...).u16(i + 1)
		order.raw(0)
		row := leaf(4, 0x251a, (&packer{}).u16(0).str(t.Name).raw(wide, 0, 0, 0, 0, 0).raw(mark...).u16(i+1).raw(0, 0, 0, 0).raw(uid...))
		first, second = append(first, row), append(second, row.clone())
		members.u16(i)

		ch := (&packer{}).str(t.Name).raw(wide).u32(chs)
		clips := append([]NewClip(nil), t.Clips...)
		sort.SliceStable(clips, func(a, b int) bool { return clips[a].Start < clips[b].Start })
		for c := 0; c < chs; c++ {
			ch.u16(line)
			line++
			pl := &tnode{bt: 3, ct: 0x1052, data: [][]byte{(&packer{}).str(t.Name).u32(len(clips)).b}}
			for _, x := range clips {
				mute := byte(0)
				if x.Muted {
					mute = 1
				}
				at := leaf(8, 0x104f, (&packer{}).raw(mute, 0).u32(index[key{x.File, c, x.Offset, x.Length}]).raw(0).num(x.Start, 8).
					raw(3, 0xfe, 0xff, 0, 0, 0, 0).raw(bytes.Repeat([]byte{0xff}, 8)...).raw(0, 0))
				pl.kids = append(pl.kids, &tnode{bt: 1, ct: 0x1050, kids: []*tnode{at}, data: [][]byte{nil, {0}}})
				pl.data = append(pl.data, nil)
			}
			pl.data[len(pl.data)-1] = append(pl.data[len(pl.data)-1], 1, 0)
			playlists = append(playlists, pl)
		}
		channels = append(channels, leaf(4, 0x1014, ch.raw(0, 0, 0, 0).raw(id()...).u16(int(wide))))

		m := models[t.Stereo].clone()
		m.replace([]byte("@NAME@"), pascal(t.Name))
		m.replace([]byte("@TRACK-ID@"), mark)
		m.replace([]byte("@TRACK-UID@"), uid)
		m.data[1] = (&packer{}).u32(i).u16(1).u16(i).raw(0, 0, 0xff, 0xff).b
		slots, guids := &packer{}, random(160)
		for k := 0; k < 10; k++ {
			slots.u32(slot)
			slot++
		}
		m.replace([]byte("@SLOTS@"), slots.b)
		m.replace([]byte("@SLOT-UIDS@"), guids)
		if err := setFader(m, t); err != nil {
			return nil, err
		}
		mixer = append(mixer, m)
	}
	tail := heads.data[len(heads.data)-2]
	screen := heads.kids[len(heads.kids)-1]
	heads.kids, heads.data = append(append([]*tnode(nil), first...), second...), [][]byte{order.b}
	for i := range heads.kids {
		var b []byte
		if i == len(first)-1 {
			b = (&packer{}).u32(len(second)).b
		}
		heads.data = append(heads.data, b)
	}
	heads.data[len(heads.data)-1] = tail
	heads.kids, heads.data = append(heads.kids, screen), append(heads.data, nil)
	s.block(0x1054).list(playlists)
	s.block(0x1015).list(channels)
	strips.list(mixer)
	s.block(0x202b).replace([]byte("@MEMBERS@"), members.b)
	if err := s.reindex(); err != nil {
		return nil, err
	}
	d := s.bytes()
	for _, w := range []string{"@PATH@", "@SESSION-ID@", "@BOUNCE@", "@NAME@", "@TRACK-ID@", "@TRACK-UID@", "@SLOTS@", "@SLOT-UIDS@", "@MEMBERS@"} {
		if bytes.Contains(d, []byte(w)) {
			return nil, fmt.Errorf("a part of the model was not filled in: %s", w)
		}
	}
	if _, err := Rewrite(d, nil); err != nil {
		return nil, err
	}
	return d, nil
}

func (n *tnode) replaceOnce(old, with []byte) bool {
	for i := range n.data {
		if bytes.Contains(n.data[i], old) {
			n.data[i] = bytes.Replace(n.data[i], old, with, 1)
			return true
		}
	}
	for _, k := range n.kids {
		if k.replaceOnce(old, with) {
			return true
		}
	}
	return false
}

// setFader writes the level, mute and pan of a track's output, both where they are kept: as they stand, and as
// automation lists of one point.
func setFader(m *tnode, t NewTrack) error {
	o := m.find(0x260d)
	if o == nil || o.find(0x1029) == nil || len(o.of(0x260a)) < 2 || len(o.of(0x260c)) < 1 {
		return errors.New("the model's fader is not in the expected form")
	}
	now := o.find(0x1029).data[0]
	put := func(l *tnode, v float64) { binary.LittleEndian.PutUint16(l.data[0][26:], uint16(int16(math.Round(v)))) }
	db := math.Max(-144, math.Min(12, t.DB)) * 10
	binary.LittleEndian.PutUint32(now[1:], uint32(int32(math.Round(db))))
	put(o.of(0x260a)[0], db)
	if t.Muted {
		now[5] = 1
		put(o.of(0x260a)[1], 10)
	}
	if !t.Stereo {
		pan := math.Round(math.Max(-1, math.Min(1, t.Pan)) * 100)
		binary.LittleEndian.PutUint32(now[13:], uint32(int32(pan)))
		binary.LittleEndian.PutUint32(now[99:], uint32(int32(pan)))
		put(o.of(0x260c)[0].find(0x260a), pan)
	}
	return nil
}
