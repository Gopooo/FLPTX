package ptx

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

// Accents, ™ and emoji in file names do not always survive a zip, a USB stick or a Mac: "™" can come back as "Ôäó",
// "é" as "e" with a separate accent, or as "_". The functions here tell that such names are the same.

var oldCharsets = []*charmap.Charmap{charmap.CodePage850, charmap.CodePage437, charmap.Windows1252, charmap.Macintosh, charmap.ISO8859_1}

func plain(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func foldName(s string) string { return strings.ToLower(strings.TrimSpace(norm.NFC.String(s))) }

// NameKeys are the names a file name can stand for, in lower case. Two names are of the same file when they share one.
func NameKeys(s string) []string {
	if plain(s) {
		return []string{foldName(s)}
	}
	var out []string
	add := func(s string) {
		k := foldName(s)
		for _, o := range out {
			if o == k {
				return
			}
		}
		out = append(out, k)
	}
	if !utf8.ValidString(s) { // written by an old system in its own alphabet
		for _, cm := range []*charmap.Charmap{charmap.Macintosh, charmap.Windows1252, charmap.CodePage850} {
			if t, err := cm.NewDecoder().String(s); err == nil {
				add(t)
			}
		}
		return out
	}
	add(s)
	for _, cm := range oldCharsets { // UTF-8 that was read as another alphabet
		if t, ok := unread(s, cm); ok {
			add(t)
		}
	}
	return out
}

// unread gives back the text whose UTF-8 bytes were taken for characters of cm.
func unread(s string, cm *charmap.Charmap) (string, bool) {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		c, ok := cm.EncodeRune(r)
		if !ok {
			if r < 0x80 || r > 0x9f { // Windows keeps the bytes that have no character
				return "", false
			}
			c = byte(r)
		}
		b = append(b, c)
	}
	return string(b), utf8.Valid(b) && !plain(string(b))
}

// sameName compares two names, without their extension.
func sameName(a, b string) bool {
	for _, x := range NameKeys(a) {
		for _, y := range NameKeys(b) {
			if x == y {
				return true
			}
		}
	}
	return false
}

// blanked matches the names where the characters a system refuses were replaced by _ or ?. nil when s has none.
func blanked(s string) *regexp.Regexp {
	var sb strings.Builder
	sb.WriteString(`(?i)^\s*`)
	odd, run := false, false
	for _, r := range strings.TrimSpace(norm.NFC.String(s)) {
		if r > unicode.MaxASCII || strings.ContainsRune(`<>:"|?*`, r) {
			if !run {
				sb.WriteString(`[_?\x{FFFD}]+`)
			}
			odd, run = true, true
			continue
		}
		run = false
		sb.WriteString(regexp.QuoteMeta(string(r)))
	}
	if !odd {
		return nil
	}
	re, _ := regexp.Compile(sb.String() + `\s*$`)
	return re
}

func bareName(s string) string { return strings.TrimSuffix(s, filepath.Ext(s)) }
