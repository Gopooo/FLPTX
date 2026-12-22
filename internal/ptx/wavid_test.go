package ptx

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestNumberWAV(t *testing.T) {
	riff := func(chunks ...[]byte) []byte {
		b := bytes.Join(chunks, nil)
		return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(b)+4)), append([]byte("WAVE"), b...)...)
	}
	chunk := func(n string, b ...byte) []byte { return append(append([]byte(n), u32(uint32(len(b)))...), b...) }
	p := filepath.Join(t.TempDir(), "a.wav")
	plain := riff(chunk("data", 1, 2, 3)) // an odd block without its last byte
	os.WriteFile(p, plain, 0o644)
	taken := map[FileID]bool{}
	id, err := NumberWAV(p, taken)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if int(binary.LittleEndian.Uint32(b[4:])) != len(b)-8 || !bytes.Equal(b[8:23], plain[8:]) || string(b[24:28]) != "umid" || !bytes.Equal(b[36:48], id[:]) {
		t.Fatalf("% x", b)
	}
	if again, err := NumberWAV(p, map[FileID]bool{}); err != nil || again != id {
		t.Fatal("a number that is there is kept", err)
	}
	if other, err := NumberWAV(p, taken); err != nil || other == id {
		t.Fatal("two sounds with one number", err)
	}
	if c, _ := os.ReadFile(p); len(c) != len(b) {
		t.Fatal("two blocks")
	}
	os.WriteFile(p, append(riff(chunk("data", 1, 2)), 9, 9, 9), 0o644)
	if _, err := NumberWAV(p, taken); err != ErrWAVForm {
		t.Fatal(err)
	}
}
