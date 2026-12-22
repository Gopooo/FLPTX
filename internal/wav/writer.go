package wav

import (
	"encoding/binary"
	"math"
	"os"
	"time"
)

// Writer writes a 24-bit WAV file bit by bit, as it is recorded. The length in its header is brought up to date
// every second, so that the file can be read whatever happens to the program.
type Writer struct {
	f      *os.File
	ch     int
	bytes  int64
	peak   float64
	marked time.Time
}

const headerSize = 44

// Create starts a file. It never replaces one.
func Create(path string, rate, ch int) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	h := append([]byte("RIFF"), 36, 0, 0, 0)
	h = append(h, "WAVEfmt "...)
	h = le.AppendUint32(h, 16)
	h = le.AppendUint16(h, 1)
	h = le.AppendUint16(h, uint16(ch))
	h = le.AppendUint32(h, uint32(rate))
	h = le.AppendUint32(h, uint32(rate*ch*3))
	h = le.AppendUint16(h, uint16(ch*3))
	h = le.AppendUint16(h, 24)
	h = append(append(h, "data"...), 0, 0, 0, 0)
	if _, err = f.Write(h); err != nil {
		f.Close()
		return nil, err
	}
	return &Writer{f: f, ch: ch, marked: time.Now()}, nil
}

// Write adds samples, interleaved.
func (w *Writer) Write(d []float32) error {
	b := make([]byte, 0, 3*len(d))
	for _, v := range d {
		x := float64(v)
		if x != x { // not a number
			x = 0
		}
		w.peak = math.Max(w.peak, math.Abs(x))
		n := int32(math.Round(math.Max(-1, math.Min(x, 8388607.0/8388608)) * 8388608))
		b = append(b, byte(n), byte(n>>8), byte(n>>16))
	}
	if _, err := w.f.WriteAt(b, headerSize+w.bytes); err != nil {
		return err
	}
	w.bytes += int64(len(b))
	if time.Since(w.marked) > time.Second {
		w.marked = time.Now()
		return w.mark()
	}
	return nil
}

func (w *Writer) mark() error {
	le := binary.LittleEndian
	if _, err := w.f.WriteAt(le.AppendUint32(nil, uint32(36+w.bytes+w.bytes&1)), 4); err != nil {
		return err
	}
	_, err := w.f.WriteAt(le.AppendUint32(nil, uint32(w.bytes)), 40)
	return err
}

// Frames is how much was written.
func (w *Writer) Frames() int64 { return w.bytes / int64(3*w.ch) }

// Peak is the loudest sample so far.
func (w *Writer) Peak() float64 { return w.peak }

// Close ends the file.
func (w *Writer) Close() error {
	var err error
	if w.bytes&1 == 1 {
		_, err = w.f.WriteAt([]byte{0}, headerSize+w.bytes)
	}
	if e := w.mark(); err == nil {
		err = e
	}
	if e := w.f.Sync(); err == nil {
		err = e
	}
	if e := w.f.Close(); err == nil {
		err = e
	}
	return err
}
