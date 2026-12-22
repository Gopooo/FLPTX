// Package sound reads the compressed and less common sound files FL Studio plays.
package sound

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/gen2brain/aac"
	"github.com/jfreymuth/oggvorbis"
	"github.com/mewkiz/flac"

	"github.com/alengaa/ptx-to-flp/internal/mp3"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// Exts are the files Read can be tried on.
var Exts = []string{".wav", ".mp3", ".m4a", ".mp4", ".aac", ".flac", ".ogg", ".aif", ".aiff"}

// Known tells whether a name is that of a sound that can be read.
func Known(name string) bool {
	e := strings.ToLower(filepath.Ext(name))
	for _, x := range Exts {
		if x == e {
			return true
		}
	}
	return false
}

// Read decodes a sound. The kind is found from the content, not the name; "WAV" sounds have First 0 and Last the
// whole length, others can have silence of the encoder around the sound, see mp3.Decoded.
func Read(path string) (d *mp3.Decoded, kind string, err error) {
	h := make([]byte, 12)
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	n, _ := io.ReadFull(f, h)
	f.Close()
	h = h[:n]
	defer func() { // a damaged file must not stop the others
		if r := recover(); r != nil {
			d, err = nil, fmt.Errorf("the file is damaged (%v)", r)
		}
		if err == nil && (d == nil || d.Channels < 1 || d.Rate < 1 || len(d.Data) < d.Channels) {
			d, err = nil, errors.New("there is no sound in the file")
		}
	}()
	at := func(i int, s string) bool { return len(h) >= i+len(s) && string(h[i:i+len(s)]) == s }
	switch {
	case at(0, "RIFF"), at(0, "RF64"), at(0, "RIFX"):
		s, err := wav.Read(path)
		if err != nil {
			return nil, "WAV", err
		}
		return &mp3.Decoded{Rate: s.Rate, Channels: s.Channels, Data: s.Data, Last: s.Frames()}, "WAV", nil
	case at(4, "ftyp"):
		return whole(readMP4(path))
	case at(0, "fLaC"):
		d, err = readFLAC(path)
		return d, "FLAC", err
	case at(0, "OggS"):
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, "OGG", err
		}
		x, form, err := oggvorbis.ReadAll(bytes.NewReader(b))
		if err != nil {
			return nil, "OGG", fmt.Errorf("only Ogg Vorbis can be read: %w", err)
		}
		return whole(&mp3.Decoded{Rate: form.SampleRate, Channels: form.Channels, Data: x}, "OGG", nil)
	case at(0, "FORM"):
		d, err = readAIFF(path)
		return whole(d, "AIFF", err)
	case len(h) > 2 && h[0] == 0xff && h[1]&0xf6 == 0xf0: // AAC without a container
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, "AAC", err
		}
		r, err := aac.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, "AAC", err
		}
		d = &mp3.Decoded{}
		buf := make([]float32, 1<<16)
		for {
			n, err := r.Read(buf)
			d.Data = append(d.Data, buf[:n]...)
			if err == io.EOF || err == nil && n == 0 {
				break
			}
			if err != nil {
				return nil, "AAC", err
			}
		}
		c := r.Config()
		if d.Rate, d.Channels = c.SampleRate, c.Channels; c.SBR {
			d.Rate = c.ExtSampleRate
		}
		return whole(d, "AAC", nil)
	case at(0, "\x30\x26\xb2\x75"):
		return nil, "WMA", errors.New("WMA files cannot be read, convert it to WAV")
	case at(0, "wvpk"):
		return nil, "WavPack", errors.New("WavPack files cannot be read, convert it to WAV")
	}
	if d, err = mp3.Read(path); err != nil && !strings.EqualFold(filepath.Ext(path), ".mp3") {
		err = errors.New("this kind of file cannot be read, convert it to WAV")
	}
	return d, "MP3", err
}

// whole sets the end of a sound that has none.
func whole(d *mp3.Decoded, kind string, err error) (*mp3.Decoded, string, error) {
	if err == nil && d != nil && d.Channels > 0 && d.Last == 0 {
		d.Last = len(d.Data) / d.Channels
	}
	if err == nil && d != nil && len(d.Cuts) == 0 {
		d.Cuts = []mp3.Cut{{First: d.First, Last: d.Last}}
	}
	return d, kind, err
}

func readFLAC(path string) (*mp3.Decoded, error) {
	s, err := flac.Open(path)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	ch := int(s.Info.NChannels)
	d := &mp3.Decoded{Rate: int(s.Info.SampleRate), Channels: ch}
	full := math.Exp2(float64(s.Info.BitsPerSample) - 1)
	for {
		f, err := s.ParseNext()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		for i := range f.Subframes[0].Samples {
			for c := 0; c < ch; c++ {
				d.Data = append(d.Data, float32(float64(f.Subframes[c].Samples[i])/full))
			}
		}
	}
	d.Last = len(d.Data) / max(ch, 1)
	return d, nil
}

func readAIFF(path string) (*mp3.Decoded, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	be := binary.BigEndian
	if len(b) < 12 || string(b[8:11]) != "AIF" {
		return nil, errors.New("not an AIFF file")
	}
	d := &mp3.Decoded{}
	bits, form := 0, "NONE"
	var data []byte
	for at := 12; at+8 <= len(b); {
		id, n := string(b[at:at+4]), int(be.Uint32(b[at+4:]))
		c := b[at+8 : min(at+8+n, len(b))]
		switch id {
		case "COMM":
			if len(c) < 18 {
				return nil, errors.New("not an AIFF file")
			}
			d.Channels, bits = int(be.Uint16(c)), int(be.Uint16(c[6:]))
			d.Rate = int(math.Round(math.Ldexp(float64(be.Uint64(c[10:])), int(be.Uint16(c[8:])&0x7fff)-16383-63)))
			if string(b[8:12]) == "AIFC" && len(c) >= 22 {
				form = string(c[18:22])
			}
		case "SSND":
			if len(c) > 8 {
				data = c[min(8+int(be.Uint32(c)), len(c)):]
			}
		}
		at += 8 + n + n&1
	}
	w := (bits + 7) / 8
	switch form {
	case "NONE", "twos", "sowt", "in24", "in32":
	case "fl32", "FL32":
		w = 4
	default:
		return nil, fmt.Errorf("AIFF with %q compression cannot be read", form)
	}
	if w < 1 || w > 4 {
		return nil, fmt.Errorf("AIFF with %d bits cannot be read", bits)
	}
	for i := 0; i+w <= len(data); i += w {
		var v uint32
		for k := 0; k < w; k++ {
			if form == "sowt" {
				v |= uint32(data[i+w-1-k]) << (24 - 8*k)
			} else {
				v |= uint32(data[i+k]) << (24 - 8*k)
			}
		}
		if strings.EqualFold(form, "fl32") {
			d.Data = append(d.Data, math.Float32frombits(v))
		} else {
			d.Data = append(d.Data, float32(float64(int32(v))/(1<<31)))
		}
	}
	return d, nil
}
