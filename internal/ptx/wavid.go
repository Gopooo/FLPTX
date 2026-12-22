package ptx

import (
	"encoding/binary"
	"errors"
	"os"
)

// FileID is the number Pro Tools gives a sound, in the session and in the "umid" block of the WAV file. It finds
// the sounds of a session that was moved by this number: a file with the right name and no number is not taken
// (tried with Pro Tools 12.5; the number in the "bext" block alone is not enough).
type FileID [12]byte

// NewFileID makes a new number.
func NewFileID() FileID {
	id := FileID{0, 0, 0, 0x2a}
	copy(id[4:], random(8))
	return id
}

// ErrWAVForm is returned for a WAV file whose blocks do not follow each other up to its end.
var ErrWAVForm = errors.New("the blocks of this WAV file are not in order")

// NumberWAV gives the number of a WAV file, and writes one in it when it has none, or one that is in taken.
// Everything else in the file stays as it is.
func NumberWAV(path string, taken map[FileID]bool) (FileID, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return FileID{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return FileID{}, err
	}
	le := binary.LittleEndian
	h := make([]byte, 12)
	if _, err = f.ReadAt(h, 0); err != nil || string(h[:4]) != "RIFF" || string(h[8:]) != "WAVE" {
		return FileID{}, ErrWAVForm
	}
	end := int64(12)
	for end+8 <= st.Size() {
		if _, err = f.ReadAt(h[:8], end); err != nil {
			return FileID{}, err
		}
		n := int64(le.Uint32(h[4:]))
		if string(h[:4]) == "umid" && n == 24 && end+32 <= st.Size() {
			var id FileID
			if _, err = f.ReadAt(id[:], end+12); err != nil {
				return FileID{}, err
			}
			if id != (FileID{}) && !taken[id] {
				taken[id] = true
				return id, nil
			}
			id = NewFileID()
			taken[id] = true
			_, err = f.WriteAt(id[:], end+12)
			return id, err
		}
		end += 8 + n + n&1
	}
	if end != st.Size() && end != st.Size()+1 || end > 0xffff0000 {
		return FileID{}, ErrWAVForm
	}
	id := NewFileID()
	taken[id] = true
	b := append(le.AppendUint32([]byte("umid"), 24), 0, 0, 0, 0)
	b = append(append(b, id[:]...), make([]byte, 8)...)
	if _, err = f.WriteAt(b, end); err == nil {
		_, err = f.WriteAt(le.AppendUint32(nil, uint32(end+int64(len(b))-8)), 4)
	}
	return id, err
}
