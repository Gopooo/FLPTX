// Package mp3 writes MP3 files at 320 kbps.
package mp3

import (
	"bufio"
	"fmt"
	"math"
	"os"

	"github.com/alengaa/ptx-to-flp/internal/stretch"
	shine "github.com/braheezy/shine-mp3/pkg/mp3"
)

const frame = 1152 // samples in an MP3 frame at 32 kHz and over

// Write saves interleaved stereo samples. An MP3 cannot hold more than 48 kHz: higher rates are brought down.
func Write(path string, rate int, data []float32, progress func(float64)) (err error) {
	for rate > 48000 {
		if rate%2 != 0 {
			return fmt.Errorf("no MP3 at %d Hz", rate)
		}
		data, rate = stretch.Rate(data, 2, rate, rate/2), rate/2
	}
	if rate != 48000 && rate != 44100 && rate != 32000 {
		return fmt.Errorf("no MP3 at %d Hz", rate)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			os.Remove(path)
		}
	}()
	enc := newEncoder(rate)
	quiet := math.Pow(10, -1.0/20) * 32767 // the encoder's own filters make everything 1 dB louder
	w := bufio.NewWriterSize(f, 1<<20)
	pcm := make([]int16, 2*frame)
	left := 0                      // bytes of the frames still inside the encoder
	total := len(data) + 2*2*frame // the encoder is late by a little over a frame: push the end out
	for at := 0; at < total; at += len(pcm) {
		for i := range pcm {
			pcm[i] = 0
			if at+i < len(data) {
				pcm[i] = int16(math.Round(math.Max(-1, math.Min(1, float64(data[at+i]))) * quiet))
			}
		}
		out, n := enc.EncodeBufferInterleaved(pcm)
		left += int(enc.Mpeg.BitsPerFrame/8) - n
		if _, err = w.Write(out[:n]); err != nil {
			return err
		}
		if progress != nil && at/len(pcm)%100 == 0 {
			progress(float64(at) / float64(total))
		}
	}
	if left > 0 { // the end of the last frame, silent
		if _, err = w.Write(make([]byte, left)); err != nil {
			return err
		}
	}
	return w.Flush()
}

// newEncoder sets 320 kbps, which the library fixes at 128.
func newEncoder(rate int) *shine.Encoder {
	e := shine.NewEncoder(rate, 2)
	e.Mpeg.Bitrate, e.Mpeg.BitrateIndex = 320, 14
	slots := frame / float64(rate) * 320000 / 8
	e.Mpeg.WholeSlotsPerFrame = int64(slots)
	e.Mpeg.FracSlotsPerFrame = slots - math.Floor(slots)
	e.Mpeg.SlotLag, e.Mpeg.Padding = -e.Mpeg.FracSlotsPerFrame, 0
	return e
}
