// Command mkres writes the Windows resources of FLPTX (icon and version information) as a COFF
// object that the Go linker adds to the .exe: go run ./tools/mkres VERSION
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"
)

type res struct {
	typ, id int
	data    []byte
}

func le16(b *bytes.Buffer, v int) { binary.Write(b, binary.LittleEndian, uint16(v)) }
func le32(b *bytes.Buffer, v int) { binary.Write(b, binary.LittleEndian, uint32(v)) }

func utf16z(s string) []byte {
	var b bytes.Buffer
	for _, c := range utf16.Encode([]rune(s)) {
		le16(&b, int(c))
	}
	le16(&b, 0)
	return b.Bytes()
}

func pad4(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// node is one entry of a VS_VERSIONINFO tree.
func node(key string, value []byte, text bool, kids ...[]byte) []byte {
	var b bytes.Buffer
	le16(&b, 0) // length, set below
	vl := len(value)
	if text {
		vl = len(value) / 2
	}
	le16(&b, vl)
	t := 0
	if text {
		t = 1
	}
	le16(&b, t)
	b.Write(utf16z(key))
	pad4(&b)
	b.Write(value)
	pad4(&b)
	for _, k := range kids {
		b.Write(k)
		pad4(&b)
	}
	out := b.Bytes()
	binary.LittleEndian.PutUint16(out, uint16(len(out)))
	return out
}

func version(v string) []byte {
	n := [4]int{}
	for i, p := range strings.SplitN(strings.SplitN(v, "-", 2)[0], ".", 4) {
		n[i], _ = strconv.Atoi(p)
	}
	var fixed bytes.Buffer
	for _, x := range []int{0xFEEF04BD, 0x00010000, n[0]<<16 | n[1], n[2]<<16 | n[3], n[0]<<16 | n[1], n[2]<<16 | n[3],
		0x3F, 0, 0x00040004, 1, 0, 0, 0} {
		le32(&fixed, x)
	}
	str := func(k, v string) []byte { return node(k, utf16z(v), true) }
	table := node("040904B0", nil, false,
		str("CompanyName", "FLPTX"), str("FileDescription", "FLPTX - Pro Tools sessions to FL Studio"),
		str("FileVersion", v), str("InternalName", "FLPTX"), str("LegalCopyright", "MIT License. Based on ptx-to-flp by alengaa."),
		str("OriginalFilename", "FLPTX.exe"), str("ProductName", "FLPTX"), str("ProductVersion", v))
	var tr bytes.Buffer
	le16(&tr, 0x0409)
	le16(&tr, 0x04B0)
	return node("VS_VERSION_INFO", fixed.Bytes(), false,
		node("StringFileInfo", nil, false, table),
		node("VarFileInfo", nil, false, node("Translation", tr.Bytes(), false)))
}

// iconGroup is the resource number of the icon: Wails loads number 3 for its window.
const iconGroup = 3

func icons(ico []byte) []res {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		panic("not an .ico file")
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	var out []res
	var grp bytes.Buffer
	le16(&grp, 0)
	le16(&grp, 1)
	le16(&grp, n)
	for i := 0; i < n; i++ {
		e := ico[6+16*i:]
		size, off := int(binary.LittleEndian.Uint32(e[8:])), int(binary.LittleEndian.Uint32(e[12:]))
		out = append(out, res{3, i + 1, ico[off : off+size]})
		grp.Write(e[:12])
		le16(&grp, i+1)
	}
	return append(out, res{14, iconGroup, grp.Bytes()})
}

// coff lays out a resource directory (type, id, language 0x409) and its data, with a relocation
// for each data address so the linker can place the section anywhere.
func coff(rs []res) []byte {
	types := map[int][]res{}
	var order []int
	for _, r := range rs {
		if _, ok := types[r.typ]; !ok {
			order = append(order, r.typ)
		}
		types[r.typ] = append(types[r.typ], r)
	}
	dir := func(b *bytes.Buffer, n int) {
		le32(b, 0)
		le32(b, 0)
		le16(b, 0)
		le16(b, 0)
		le16(b, 0)
		le16(b, n)
	}
	// sizes: root, one directory per type, one per resource, then the data entries
	rootLen := 16 + 8*len(order)
	typeLen := 0
	for _, t := range order {
		typeLen += 16 + 8*len(types[t])
	}
	langLen := 24 * len(rs) // a 16-byte directory and one entry for each resource
	entryAt := rootLen + typeLen + langLen
	dataAt := entryAt + 16*len(rs)
	var b bytes.Buffer
	var relocs []int
	dir(&b, len(order))
	at := rootLen
	for _, t := range order {
		le32(&b, t)
		le32(&b, 0x80000000|at)
		at += 16 + 8*len(types[t])
	}
	langAt := rootLen + typeLen
	k := 0
	for _, t := range order {
		dir(&b, len(types[t]))
		for _, r := range types[t] {
			le32(&b, r.id)
			le32(&b, 0x80000000|(langAt+24*k))
			k++
		}
	}
	for i := range rs {
		_ = i
	}
	k = 0
	for _, t := range order {
		for range types[t] {
			dir(&b, 1)
			le32(&b, 0x409)
			le32(&b, entryAt+16*k)
			k++
		}
	}
	data := dataAt
	for _, t := range order {
		for _, r := range types[t] {
			relocs = append(relocs, b.Len())
			le32(&b, data)
			le32(&b, len(r.data))
			le32(&b, 0)
			le32(&b, 0)
			data += (len(r.data) + 7) &^ 7
		}
	}
	for _, t := range order {
		for _, r := range types[t] {
			b.Write(r.data)
			for b.Len()%8 != 0 {
				b.WriteByte(0)
			}
		}
	}
	raw := b.Bytes()
	var o bytes.Buffer
	const hdr, sect = 20, 40
	relAt := hdr + sect + len(raw)
	symAt := relAt + 10*len(relocs)
	le16(&o, 0x8664)
	le16(&o, 1)
	le32(&o, 0)
	le32(&o, symAt)
	le32(&o, 1)
	le16(&o, 0)
	le16(&o, 0)
	o.WriteString(".rsrc\x00\x00\x00")
	le32(&o, 0)
	le32(&o, 0)
	le32(&o, len(raw))
	le32(&o, hdr+sect)
	le32(&o, relAt)
	le32(&o, 0)
	le16(&o, len(relocs))
	le16(&o, 0)
	le32(&o, 0x40000040)
	o.Write(raw)
	for _, r := range relocs {
		le32(&o, r)
		le32(&o, 0)
		le16(&o, 3) // IMAGE_REL_AMD64_ADDR32NB
	}
	o.WriteString(".rsrc\x00\x00\x00")
	le32(&o, 0)
	le16(&o, 1)
	le16(&o, 0)
	o.WriteByte(3)
	o.WriteByte(0)
	le32(&o, 4)
	return o.Bytes()
}

// manifest asks Windows for sharp text on high-resolution screens and the modern controls.
const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly manifestVersion="1.0" xmlns="urn:schemas-microsoft-com:asm.v1" xmlns:asmv3="urn:schemas-microsoft-com:asm.v3">
  <assemblyIdentity type="win32" name="FLPTX" version="1.0.0.0" processorArchitecture="*"/>
  <dependency><dependentAssembly><assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/></dependentAssembly></dependency>
  <asmv3:application><asmv3:windowsSettings>
    <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
    <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">permonitorv2,permonitor</dpiAwareness>
  </asmv3:windowsSettings></asmv3:application>
</assembly>`

func main() {
	// mkres VERSION [OUT.syso] [manifest]
	v, out := "0.0.0", "cmd/ptx-to-flp/rsrc_windows_amd64.syso"
	if len(os.Args) > 1 {
		v = os.Args[1]
	}
	if len(os.Args) > 2 {
		out = os.Args[2]
	}
	ico, err := os.ReadFile("cmd/ptx-to-flp/assets/flptx.ico")
	if err != nil {
		panic(err)
	}
	rs := append(icons(ico), res{16, 1, version(v)})
	if len(os.Args) > 3 && os.Args[3] == "manifest" {
		rs = append(rs, res{24, 1, []byte(manifest)})
	}
	if err := os.WriteFile(out, coff(rs), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("resources written for version", v)
}
