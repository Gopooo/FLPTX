// Package alac decodes Apple Lossless. It is a copy of github.com/alicebob/alac (MIT), changed to take the
// settings of the file instead of fixed ones.
package alac

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// New makes a decoder from the 24 bytes of settings of an MP4 file.
func New(c []byte) (a *Alac, rate, channels, bits int, err error) {
	if len(c) < 24 {
		return nil, 0, 0, 0, errors.New("alac: no settings")
	}
	bits, channels, rate = int(c[5]), int(c[9]), int(binary.BigEndian.Uint32(c[20:]))
	frame := binary.BigEndian.Uint32(c)
	if bits != 16 && bits != 24 || channels < 1 || channels > 2 || rate < 1000 || frame == 0 || frame > 1<<16 {
		return nil, 0, 0, 0, fmt.Errorf("alac: %d bits, %d channels are not supported", bits, channels)
	}
	a = create_alac(bits, channels)
	a.setinfo_max_samples_per_frame = frame
	a.setinfo_7a = c[4]
	a.setinfo_sample_size = c[5]
	a.setinfo_rice_historymult = c[6]
	a.setinfo_rice_initialhistory = c[7]
	a.setinfo_rice_kmodifier = c[8]
	a.setinfo_7f = c[9]
	a.setinfo_80 = binary.BigEndian.Uint16(c[10:])
	a.setinfo_82 = binary.BigEndian.Uint32(c[12:])
	a.setinfo_86 = binary.BigEndian.Uint32(c[16:])
	a.setinfo_8a_rate = uint32(rate)
	a.allocateBuffers()
	return a, rate, channels, bits, nil
}

// Decode decodes a packet; nil when it is damaged.
func (a *Alac) Decode(f []byte) (out []byte) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	return a.decodeFrame(append(append([]byte(nil), f...), 0, 0, 0, 0))
}
