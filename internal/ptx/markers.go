package ptx

// MarkerTick is a memory location on the musical grid.
type MarkerTick struct {
	Name  string
	Ticks uint64 // from the session start, TicksPerBeat to the beat
}

// extractMarkers reads the memory locations (0x2077) that mark a place, once each: some sessions
// store the whole list twice.
func extractMarkers(d []byte, top []*pblock) []MarkerTick {
	var out []MarkerTick
	seen := map[MarkerTick]bool{}
	for _, b := range findByCT(top, 0x2077) {
		n, after := readPTString(d, b.off+8)
		if n == "" || after+5 > len(d) || d[b.off+4]&0x80 != 0 { // 0x80: a view setting, not a place
			continue
		}
		if v := rd5(d, after); v >= zeroTicks && v-zeroTicks < 1<<40 {
			m := MarkerTick{n, v - zeroTicks}
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	return out
}
