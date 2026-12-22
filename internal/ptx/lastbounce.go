package ptx

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"unicode/utf8"
)

// LastBounce is where Pro Tools last bounced the session, as its bounce window remembers it.
type LastBounce struct {
	Name   string // without extension; may be empty
	Folder string // "/" between the folders, the disk first
}

// ReadLastBounce reads the last bounce of a session; ok is false when it holds no name.
func ReadLastBounce(path string) (b LastBounce, ok bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return b, false
	}
	d, err := decryptPTX(raw)
	if err != nil {
		return b, false
	}
	b = lastBounce(d, findTopBlocks(d))
	return b, b.Name != ""
}

func lastBounce(d []byte, top []*pblock) LastBounce {
	for _, b := range findByCT(top, 0x204B) {
		if x := parseBounce(d[b.off : b.off+b.size]); x.Folder != "" {
			return x
		}
	}
	return LastBounce{}
}

// parseBounce finds, in the bounce settings: u32 count, that many folder names, the file name, 01 00 01 01.
func parseBounce(p []byte) LastBounce {
	str := func(i int) (string, int) {
		if i < 0 || i+4 > len(p) {
			return "", -1
		}
		n := int(binary.LittleEndian.Uint32(p[i:]))
		if n < 0 || n > 255 || i+4+n > len(p) {
			return "", -1
		}
		s := p[i+4 : i+4+n]
		if n > 0 && (!printable(s) || !utf8.Valid(s)) {
			return "", -1
		}
		return string(s), i + 4 + n
	}
	for i := 2; i+4 <= len(p); i++ {
		n := int(binary.LittleEndian.Uint32(p[i:]))
		if n < 1 || n > 40 {
			continue
		}
		at, dirs := i+4, []string(nil)
		for ; n > 0 && at >= 0; n-- {
			var s string
			if s, at = str(at); s == "" {
				at = -1
			}
			dirs = append(dirs, strings.TrimSpace(s))
		}
		name, end := str(at)
		if end < 0 || !bytes.HasPrefix(p[end:], []byte{1, 0, 1, 1}) {
			continue
		}
		return LastBounce{strings.TrimSpace(name), strings.Trim(strings.Join(dirs, "/"), "/")}
	}
	return LastBounce{}
}
