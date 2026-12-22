package flp

import "encoding/binary"

// The templates were saved by FL Studio 26.1.6. toFL20 rewrites the finished project in the
// layout of FL Studio 21 or 20.8, which those versions and later ones can open. Every newer
// record only appends bytes to the older one, so the old layout is a prefix of the new.
const (
	legacyVersion = "20.8.4.2576"
	legacyBuild   = 2576
	legacyItem    = 32  // playlist item (60 in FL 21, 88 in FL 26)
	legacyTrack   = 66  // playlist track settings
	legacyParams  = 158 // channel parameters

	fl21Version = "21.0.3.3517"
	fl21Build   = 3517
	fl21Item    = 60 // adds clip fades and clip volume
	fl21Params  = 168
)

// events FL 20.8.4 does not write
var newerEvents = map[byte]bool{
	41: true, 42: true, 43: true, 44: true, 47: true, 48: true, 49: true, 50: true, 51: true,
	103: true, 104: true, 165: true, 166: true, 167: true, 169: true, 170: true, 172: true,
	192: true, 227: true, 242: true, 243: true, 251: true,
	200: true, // licence data of the template's owner
}

func toFL20(head []byte, evs []flEv, trackNames []string, fl208 bool) ([]byte, []flEv) {
	head = append([]byte{}, head...)
	version, build, item, params := fl21Version, uint32(fl21Build), fl21Item, fl21Params
	if fl208 {
		version, build, item, params = legacyVersion, legacyBuild, legacyItem, legacyParams
	}
	var out []flEv
	channels, track := 0, 0
	mixer := false
	for _, e := range evs {
		if newerEvents[e.id] {
			continue
		}
		if e.id == 0 && channels == 0 {
			continue // "channel enabled" before any channel exists: FL 20/21 never write this
		}
		d := append([]byte{}, e.data...)
		switch e.id {
		case 236, 204, 225:
			mixer = true // the mixer is left at its defaults
		case 133:
			mixer = false
		case 64:
			channels++
		case 199:
			d = append([]byte(version), 0)
		case 159:
			binary.LittleEndian.PutUint32(d, build)
		case 202:
			d = []byte{0, 0}
		case 215:
			d = cutTo(d, params)
		case 233:
			var pl []byte
			for i := 0; i+88 <= len(d); i += 88 {
				pl = append(pl, d[i:i+item]...)
			}
			d = pl
		case 238:
			d = cutTo(d, legacyTrack)
		}
		if mixer {
			continue
		}
		out = append(out, flEv{e.id, d})
		if e.id == 70 {
			out = append(out, flEv{22, []byte{0}}) // always present in 20.8 channels
		}
		if e.id == 238 {
			if track < len(trackNames) {
				out = append(out, flEv{239, utf16z(trackNames[track])})
			}
			track++
		}
	}
	binary.LittleEndian.PutUint16(head[10:], uint16(channels))
	return head, out
}

func cutTo(d []byte, n int) []byte {
	if len(d) > n {
		return d[:n]
	}
	return d
}
