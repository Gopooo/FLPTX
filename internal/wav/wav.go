// Package wav reads PCM and float WAV files and writes 32-bit float ones.
package wav

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
)

// Sound is decoded audio, interleaved, full scale = 1.
type Sound struct {
	Rate, Channels int
	Data           []float32
}

// Frames is the length in samples per channel.
func (s *Sound) Frames() int { return len(s.Data) / s.Channels }

// Read decodes a WAV file (16, 24 or 32-bit integer, 32 or 64-bit float, RF64 too).
func Read(path string) (*Sound, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < 12 || (string(b[:4]) != "RIFF" && string(b[:4]) != "RF64") || string(b[8:12]) != "WAVE" {
		return nil, errors.New("not a WAV file")
	}
	var format, ch, bits, rate int
	for p := 12; p+8 <= len(b); {
		id, n := string(b[p:p+4]), int(binary.LittleEndian.Uint32(b[p+4:]))
		p += 8
		if id == "data" && (uint32(n) == 0xFFFFFFFF || p+n > len(b)) {
			n = len(b) - p
		}
		if n < 0 || p+n > len(b) {
			break
		}
		c := b[p : p+n]
		switch id {
		case "fmt ":
			if n < 16 {
				return nil, errors.New("damaged WAV header")
			}
			format, ch = int(binary.LittleEndian.Uint16(c)), int(binary.LittleEndian.Uint16(c[2:]))
			rate, bits = int(binary.LittleEndian.Uint32(c[4:])), int(binary.LittleEndian.Uint16(c[14:]))
			if format == 0xFFFE && n >= 26 {
				format = int(binary.LittleEndian.Uint16(c[24:]))
			}
		case "data":
			return decode(c, format, ch, bits, rate)
		}
		p += n + n&1
	}
	return nil, errors.New("no audio data in this WAV")
}

func decode(c []byte, format, ch, bits, rate int) (*Sound, error) {
	w := bits / 8
	if ch < 1 || ch > 32 || rate < 1000 || w < 1 || (format != 1 && format != 3) {
		return nil, fmt.Errorf("unsupported WAV format (type %d, %d bits)", format, bits)
	}
	s := &Sound{Rate: rate, Channels: ch, Data: make([]float32, len(c)/(w*ch)*ch)}
	for i := range s.Data {
		x := c[i*w:]
		switch {
		case format == 3 && w == 4:
			s.Data[i] = math.Float32frombits(binary.LittleEndian.Uint32(x))
		case format == 3 && w == 8:
			s.Data[i] = float32(math.Float64frombits(binary.LittleEndian.Uint64(x)))
		case format == 1 && w == 1:
			s.Data[i] = (float32(x[0]) - 128) / 128
		case format == 1 && w == 2:
			s.Data[i] = float32(int16(binary.LittleEndian.Uint16(x))) / 32768
		case format == 1 && w == 3:
			s.Data[i] = float32(int32(uint32(x[0])<<8|uint32(x[1])<<16|uint32(x[2])<<24)) / (1 << 31)
		case format == 1 && w == 4:
			s.Data[i] = float32(int32(binary.LittleEndian.Uint32(x))) / (1 << 31)
		default:
			return nil, fmt.Errorf("unsupported WAV format (type %d, %d bits)", format, bits)
		}
	}
	return s, nil
}

// WriteFloat writes 32-bit float samples, which keep anything above full scale.
func WriteFloat(path string, rate, ch int, data []float32) error {
	n := len(data) * 4
	b := make([]byte, 0, 58+n)
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(50+n))
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 18)
	b = binary.LittleEndian.AppendUint16(b, 3)
	b = binary.LittleEndian.AppendUint16(b, uint16(ch))
	b = binary.LittleEndian.AppendUint32(b, uint32(rate))
	b = binary.LittleEndian.AppendUint32(b, uint32(rate*ch*4))
	b = binary.LittleEndian.AppendUint16(b, uint16(ch*4))
	b = binary.LittleEndian.AppendUint16(b, 32)
	b = binary.LittleEndian.AppendUint16(b, 0)
	b = append(b, "fact"...)
	b = binary.LittleEndian.AppendUint32(b, 4)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(data)/ch))
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	for _, v := range data {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
	}
	return os.WriteFile(path, b, 0o644)
}

// Write24 writes 24-bit PCM, what most studios expect. Samples beyond full scale are clipped.
func Write24(path string, rate, ch int, data []float32) error {
	n := len(data) * 3
	b := make([]byte, 0, 44+n+1)
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(36+n+n&1))
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, uint16(ch))
	b = binary.LittleEndian.AppendUint32(b, uint32(rate))
	b = binary.LittleEndian.AppendUint32(b, uint32(rate*ch*3))
	b = binary.LittleEndian.AppendUint16(b, uint16(ch*3))
	b = binary.LittleEndian.AppendUint16(b, 24)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	for _, v := range data {
		x := int32(math.Round(math.Max(-1, math.Min(float64(v), 8388607.0/8388608)) * 8388608))
		b = append(b, byte(x), byte(x>>8), byte(x>>16))
	}
	if n&1 == 1 {
		b = append(b, 0)
	}
	return os.WriteFile(path, b, 0o644)
}

// File is a WAV file read a part at a time.
type File struct {
	Path           string
	Rate, Channels int
	Frames         int64
	format, bits   int
	off            int64 // where the samples start
}

// Open reads a WAV file's header.
func Open(path string) (*File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	h := make([]byte, 40)
	if _, err := f.ReadAt(h[:12], 0); err != nil || (string(h[:4]) != "RIFF" && string(h[:4]) != "RF64") || string(h[8:12]) != "WAVE" {
		return nil, errors.New("not a WAV file")
	}
	w := &File{Path: path}
	for p := int64(12); p+8 <= st.Size(); {
		if _, err := f.ReadAt(h[:8], p); err != nil {
			break
		}
		id, n := string(h[:4]), int64(binary.LittleEndian.Uint32(h[4:]))
		p += 8
		if id == "data" {
			if n == 0xFFFFFFFF || p+n > st.Size() {
				n = st.Size() - p
			}
			b := w.bits / 8
			if w.Channels < 1 || w.Channels > 32 || w.Rate < 1000 ||
				!(w.format == 1 && b >= 1 && b <= 4 || w.format == 3 && (b == 4 || b == 8)) {
				return nil, fmt.Errorf("unsupported WAV format (type %d, %d bits)", w.format, w.bits)
			}
			w.off, w.Frames = p, n/int64(b*w.Channels)
			return w, nil
		}
		if id == "fmt " && n >= 16 {
			c := h[:min(n, 40)]
			if _, err := f.ReadAt(c, p); err != nil {
				return nil, errors.New("damaged WAV header")
			}
			w.format, w.Channels = int(binary.LittleEndian.Uint16(c)), int(binary.LittleEndian.Uint16(c[2:]))
			w.Rate, w.bits = int(binary.LittleEndian.Uint32(c[4:])), int(binary.LittleEndian.Uint16(c[14:]))
			if w.format == 0xFFFE && n >= 26 {
				w.format = int(binary.LittleEndian.Uint16(c[24:]))
			}
		}
		p += n + n&1
	}
	return nil, errors.New("no audio data in this WAV")
}

// Layout gives the bits of a sample, whether it is a floating-point one, and where the samples start in the file.
func (w *File) Layout() (bits int, float bool, at int64) { return w.bits, w.format == 3, w.off }

// Read decodes n frames from frame at, interleaved; fewer at the end of the file.
func (w *File) Read(at int64, n int) ([]float32, error) {
	n = int(min(int64(n), w.Frames-at))
	if at < 0 || n <= 0 {
		return nil, nil
	}
	f, err := os.Open(w.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fr := w.bits / 8 * w.Channels
	b := make([]byte, n*fr)
	if _, err := f.ReadAt(b, w.off+at*int64(fr)); err != nil {
		return nil, err
	}
	s, err := decode(b, w.format, w.Channels, w.bits, w.Rate)
	if err != nil {
		return nil, err
	}
	return s.Data, nil
}
