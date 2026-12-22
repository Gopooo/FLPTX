package mp3

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	decoder "github.com/alengaa/ptx-to-flp/internal/mp3/gomp3"
)

// Cut is a part of a decoded sound, in samples: from First to Last, after Lead samples of silence.
type Cut struct {
	First, Last, Lead int
	Why               string
}

// Len is its length.
func (c Cut) Len() int { return c.Lead + c.Last - c.First }

// Decoded is the sound of an MP3 file.
type Decoded struct {
	// Cuts are the ways a program can take the sound, the most likely for FL Studio first.
	Cuts           []Cut
	Rate, Channels int
	Data           []float32
	// An encoder adds silence before and after the sound. When it says how much, First and Last are where the
	// sound itself starts and ends, in samples; otherwise they are 0 and the whole length.
	First, Last int
}

// Read decodes an MP3 file.
func Read(path string) (*Decoded, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	h, err := firstFrame(b)
	if err != nil {
		return nil, err
	}
	if h.size == 576 && !h.mono {
		return nil, errors.New("stereo MP3 files under 32 kHz are not supported: make a WAV of it")
	}
	dec, err := decoder.NewDecoder(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("this MP3 cannot be read: %w", err)
	}
	pcm, err := io.ReadAll(dec) // always two channels of 16 bits
	if err != nil && len(pcm) < 4*h.size*10 {
		return nil, fmt.Errorf("this MP3 cannot be read: %w", err)
	}
	if h.tag && len(pcm) >= 4*h.size {
		pcm = pcm[4*h.size:] // the first frame holds a description, not sound
	}
	n := len(pcm) / 4
	if n == 0 {
		return nil, errors.New("this MP3 is empty")
	}
	d := &Decoded{Rate: dec.SampleRate(), Channels: 2, Last: n}
	if h.mono {
		d.Channels = 1
	}
	d.Data = make([]float32, 0, n*d.Channels)
	for i := 0; i < n; i++ {
		for c := 0; c < d.Channels; c++ {
			d.Data = append(d.Data, float32(int16(uint16(pcm[4*i+2*c])|uint16(pcm[4*i+2*c+1])<<8))/32768)
		}
	}
	const late = 529 // a decoder adds these to the encoder's own delay
	if h.delay > 0 && h.delay+late < n {
		d.First = h.delay + late
		if end := n - max(0, h.padding-late); end > d.First {
			d.Last = end
		}
	}
	// FL Studio plays all of an MP3, as far as its projects show
	d.Cuts = append(d.Cuts, Cut{Last: n, Why: "with the silence of the encoder"})
	if d.First > 0 {
		d.Cuts = append(d.Cuts, Cut{First: d.First, Last: d.Last, Why: "without the silence of the encoder"})
	}
	if h.tag {
		d.Cuts = append(d.Cuts, Cut{Last: n, Lead: h.size, Why: "with the silence of the encoder and the description frame"})
	}
	return d, nil
}

type frameInfo struct {
	mono, tag      bool
	size           int // samples in a frame
	delay, padding int
}

func firstFrame(b []byte) (frameInfo, error) {
	at := 0
	for at+10 <= len(b) && string(b[at:at+3]) == "ID3" {
		at += 10 + int(b[at+6]&127)<<21 + int(b[at+7]&127)<<14 + int(b[at+8]&127)<<7 + int(b[at+9]&127)
	}
	for ; at+4 <= len(b); at++ {
		if b[at] == 0xff && b[at+1]&0xe6 == 0xe2 && b[at+1]>>3&3 != 1 && b[at+2]>>4 != 15 && b[at+2]>>4 != 0 && b[at+2]>>2&3 != 3 { // layer 3
			break
		}
	}
	if at+4 > len(b) {
		return frameInfo{}, errors.New("this is not an MP3")
	}
	h := frameInfo{mono: b[at+3]>>6 == 3, size: 1152}
	side := 32
	if b[at+1]>>3&3 != 3 { // MPEG 2: half the frame
		h.size, side = 576, 17
	}
	if h.mono {
		side = side/2 + 1 // 17 or 9
	}
	p := at + 4 + side
	if p+8 > len(b) || string(b[p:p+4]) != "Xing" && string(b[p:p+4]) != "Info" {
		return h, nil
	}
	h.tag = true
	flags := b[p+7]
	p += 8
	for i, n := range []int{4, 4, 100, 4} {
		if flags>>i&1 == 1 {
			p += n
		}
	}
	if p+24 <= len(b) && (string(b[p:p+4]) == "LAME" || string(b[p:p+3]) == "Lav" || string(b[p:p+4]) == "Gogo") {
		h.delay = int(b[p+21])<<4 | int(b[p+22])>>4
		h.padding = int(b[p+22]&15)<<8 | int(b[p+23])
	}
	return h, nil
}
