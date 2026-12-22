package ptx

import (
	"encoding/binary"
	"testing"
)

func TestParseBounce(t *testing.T) {
	mk := func(name string, end byte) []byte {
		p := []byte{0x4b, 0x20, 1, 0, 0, 0, 0, 0, 0, 0, 2, 0, 0, 0}
		for _, s := range []string{"Disk", "Bounced Files", name} {
			p = append(binary.LittleEndian.AppendUint32(p, uint32(len(s))), s...)
		}
		return append(p, 1, 0, 1, end, 0, 0)
	}
	if b := parseBounce(mk("REF 1", 1)); b.Name != "REF 1" || b.Folder != "Disk/Bounced Files" {
		t.Fatal(b)
	}
	if b := parseBounce(mk("", 1)); b.Name != "" || b.Folder != "Disk/Bounced Files" {
		t.Fatal(b)
	}
	if b := parseBounce(mk("REF 1", 7)); b != (LastBounce{}) {
		t.Fatal(b)
	}
	for i := range mk("REF 1", 1) { // cut short: no crash
		parseBounce(mk("REF 1", 1)[:i])
	}
}
