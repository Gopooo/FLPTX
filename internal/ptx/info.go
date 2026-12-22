package ptx

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"sort"
	"strings"
	"time"
)

// Usage says how the session uses an audio file.
type Usage int

const (
	Unused  Usage = iota // in the clip list only: on no playlist
	OldTake              // on a playlist that is on no track (alternate take), not heard
	InUse                // on a track of the session
)

// Placement is one spot where a file appears.
type Placement struct {
	Playlist string
	Start    float64 // seconds
	Length   float64
	Muted    bool
}

// FileInfo describes one audio file the session registers.
type FileInfo struct {
	Name    string
	Seconds float64
	Rate    int
	Bits    int
	Created time.Time // zero if unknown; as stored, no time zone
	Usage   Usage
	Heard   float64 // seconds of the file that are on the timeline (InUse)
	Places  []Placement
	Missing bool // not found in the audio folder (only when a folder was given)
}

// Marker is a memory location.
type Marker struct {
	Name    string
	Seconds float64
	Bar     float64
}

// Info is everything the inspector shows.
type Info struct {
	Path                 string
	App, Version, System string
	Rate, Bits           int
	Tempo                []TempoEvent
	IgnoredTempo         []TempoEvent // the stored tempo map, when the clips show it is not used
	Paths                []string     // where the session was saved: newest first
	Bounce               LastBounce
	Dates                []time.Time
	Length               float64
	Markers              []Marker
	Audio                *PTXAudio
	Files                []FileInfo
	PluginNames          map[string]string // 12-byte type code -> display name
	AudioDir             string
	Unknown              []string // audio files on disk the session does not know
	Side                 *Side    // set for a project of another program
}

// Pro Tools counts seconds from 1904.
func macTime(v uint32) time.Time {
	t := time.Unix(int64(v)-2082844800, 0).UTC()
	if t.Year() < 1995 || t.After(time.Now().AddDate(0, 0, 2)) {
		return time.Time{}
	}
	return t
}

func printable(b []byte) bool {
	for _, c := range b {
		if c < 32 || c == 127 {
			return false
		}
	}
	return len(b) > 0
}

// pascalStrings finds length-prefixed strings in a block.
func pascalStrings(b []byte) []string {
	var out []string
	for i := 0; i+4 < len(b); {
		n := int(binary.LittleEndian.Uint32(b[i:]))
		if n >= 1 && n <= 255 && i+4+n <= len(b) && printable(b[i+4:i+4+n]) {
			out = append(out, string(b[i+4:i+4+n]))
			i += 4 + n
			continue
		}
		i++
	}
	return out
}

func reverse4(s string) string {
	b := []byte(s)
	for i := 0; i+4 <= len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	return string(b)
}

// Inspect reads everything the inspector shows. audioDir may be "".
func Inspect(path, audioDir string) (*Info, error) {
	if IsProject(path) {
		return inspectProject(path, audioDir)
	}
	in, err := inspect(path, audioDir)
	if s := ReadSide(path); s != nil && in != nil {
		s.describe(in)
	}
	return in, err
}

func inspect(path, audioDir string) (*Info, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	d, err := decryptPTX(raw)
	if err != nil {
		return nil, err
	}
	top := findTopBlocks(d)
	in := &Info{Path: path, AudioDir: audioDir, Rate: sessionSampleRate(d, top), PluginNames: map[string]string{}}
	in.Tempo = extractFromData(d).Events
	in.Audio, err = ReadPTXAudio(path)
	if in.Audio == nil {
		return nil, err
	}
	if b, ok := in.Audio.LeftoverTempo(in.Tempo); ok {
		in.IgnoredTempo = in.Tempo
		in.Tempo = []TempoEvent{{BPM: b}}
	}

	for _, b := range top {
		p := d[b.off : b.off+b.size]
		switch b.ct {
		case 0x0003: // application name, u32 x3 version, "Release", ..., platform
			for i, x := range pascalStrings(p) {
				switch {
				case i == 0:
					in.App = x
				case x == "MacOS" || strings.HasPrefix(x, "Windows"):
					in.System = x
				case in.Version == "" && x[0] >= '0' && x[0] <= '9' && strings.Contains(x, "."):
					in.Version = x
				}
			}
		case 0x2067:
			var cur []string
			for _, s := range pascalStrings(p) {
				if strings.HasPrefix(s, "Info #") || len(in.Paths) == 0 && (s == "CLIENT" || s == "ARTIST" || s == "PRODUCER" || s == "ENGINEER" || s == "ASSISTANT") {
					continue
				}
				cur = append(cur, s)
				l := strings.ToLower(s)
				if strings.HasSuffix(l, ".ptx") || strings.HasSuffix(l, ".ptf") || strings.HasSuffix(l, ".pts") {
					in.Paths = append(in.Paths, strings.Replace(strings.Join(cur, "/"), `:\/`, ":/", 1))
					cur = nil
				}
			}
		}
	}
	days := map[string]time.Time{}
	for i := 0; ; {
		j := bytes.Index(d[i:], []byte{0x2a, 0, 0, 0})
		if j < 0 || i+j+8 > len(d) {
			break
		}
		i += j + 4
		if t := macTime(binary.LittleEndian.Uint32(d[i:])); !t.IsZero() {
			days[t.Format("2006-01-02 15:04:05")] = t
		}
	}
	for _, t := range days {
		in.Dates = append(in.Dates, t)
	}
	sort.Slice(in.Dates, func(a, b int) bool { return in.Dates[a].Before(in.Dates[b]) })

	for _, b := range findByCT(top, 0x1017) { // name, then three 4-char codes stored reversed
		n, after := readPTString(d, b.off+3)
		if n != "" && after+12 <= len(d) {
			in.PluginNames[reverse4(string(d[after:after+12]))] = strings.TrimSpace(n)
		}
	}
	cr := &clipReader{sr: in.Rate, tempo: in.Tempo}
	for _, mk := range extractMarkers(d, top) {
		t := mk.Ticks
		in.Markers = append(in.Markers, Marker{mk.Name, float64(cr.tickSample(t)) / float64(in.Rate), float64(t)/TicksPerBeat/4 + 1})
	}
	in.Bounce = lastBounce(d, top)
	in.files(d, top)
	if audioDir != "" {
		if sc, e := ScanAudioDir(audioDir, in.Audio); e == nil {
			in.Unknown = sc.NotRegistered
		}
	}
	return in, nil
}

func (in *Info) files(d []byte, top []*pblock) {
	sr := float64(in.Rate)
	names := extractAudioFileList(d, top)
	in.Files = make([]FileInfo, len(names))
	bits := map[int]int{}
	var media []*pblock
	for _, l := range findByCT(top, 0x1004) {
		media = append(media, findByCT(l.kids, 0x1001)...)
	}
	for i, n := range names {
		f := FileInfo{Name: n}
		if len(media) == len(names) { // u32 rate, u8, u8 bits, u64 samples, ..., id with the creation time
			p := media[i].off
			f.Rate = rd4(d, p+2)
			f.Bits = int(d[p+7])
			if f.Rate > 0 {
				f.Seconds = float64(binary.LittleEndian.Uint64(d[p+8:])) / float64(f.Rate)
			}
			w := d[p : p+media[i].size]
			if k := bytes.Index(w, []byte{0x2a, 0, 0, 0}); k >= 0 && k+8 <= len(w) {
				f.Created = macTime(binary.LittleEndian.Uint32(w[k+4:]))
			}
			bits[f.Bits]++
		}
		in.Files[i] = f
	}
	for b, n := range bits {
		if n > bits[in.Bits] {
			in.Bits = b
		}
	}
	in.place()
	// where a file that is on no playlist was recorded: its longest region keeps the position
	best := map[int]int64{}
	for _, r := range extractRegionDefs(d, top) {
		if r.fileIndex < 0 || r.fileIndex >= len(in.Files) || in.Files[r.fileIndex].Usage != Unused || r.length <= best[r.fileIndex] {
			continue
		}
		best[r.fileIndex] = r.length
		f := &in.Files[r.fileIndex]
		f.Places = nil
		s := float64(r.start) / sr
		for s >= 3600 && s-3600 < in.Length+600 { // positions may count from a 01:00:00:00 start
			s -= 3600
		}
		if r.start > 0 && s < 6*3600 {
			f.Places = []Placement{{"", s, float64(r.length) / sr, false}}
		}
	}
	if in.AudioDir != "" {
		for i := range in.Files {
			in.Files[i].Missing = FindAudioFile(in.AudioDir, in.Files[i].Name) == ""
		}
	}
}

func sameAsPrevious(lines []AudioLine, l AudioLine) bool {
	for i := 1; i < len(lines); i++ {
		if lines[i].Name == l.Name && lines[i].Channel == l.Channel {
			p := lines[i-1]
			return p.Name == l.Name && len(p.Clips) > 0 && len(l.Clips) > 0 && p.Clips[0].File == l.Clips[0].File
		}
	}
	return false
}

// place finds where each file is on the timeline, and how long the song is.
func (in *Info) place() {
	sr := float64(max(in.Audio.SampleRate, 1))
	at := map[string]int{}
	for i := range in.Files {
		at[in.Files[i].Name] = i
	}
	heard := map[int][][2]float64{}
	for _, l := range in.Audio.Lines {
		if l.Channel > 0 && len(in.Audio.Lines) > 1 && sameAsPrevious(in.Audio.Lines, l) {
			continue // right side of an interleaved stereo file
		}
		for _, c := range l.Clips {
			i, ok := at[c.File]
			if !ok {
				continue
			}
			f := &in.Files[i]
			u := InUse
			if l.Inactive {
				u = OldTake
			}
			if u > f.Usage {
				f.Usage = u
				f.Places = nil
			}
			if u < f.Usage {
				continue
			}
			f.Places = append(f.Places, Placement{l.Name, float64(c.Start) / sr, float64(c.Length) / sr, c.Muted})
			if u == InUse {
				heard[i] = append(heard[i], [2]float64{float64(c.SrcOffset) / sr, float64(c.SrcOffset+c.Length) / sr})
				in.Length = math.Max(in.Length, float64(c.Start+c.Length)/sr)
			}
		}
	}
	for i, r := range heard {
		sort.Slice(r, func(a, b int) bool { return r[a][0] < r[b][0] })
		end := -1.0
		for _, x := range r {
			if x[0] > end {
				in.Files[i].Heard += x[1] - x[0]
			} else if x[1] > end {
				in.Files[i].Heard += x[1] - end
			}
			end = math.Max(end, x[1])
		}
	}
}
