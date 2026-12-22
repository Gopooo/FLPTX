package ptx

import "testing"

func TestTickSample(t *testing.T) {
	r := &clipReader{sr: 48000, tempo: []TempoEvent{{0, 100}, {4 * TicksPerBeat, 200}}}
	// 4 beats at 100 BPM = 2.4 s, then 2 beats at 200 BPM = 0.6 s
	if got := r.tickSample(6 * TicksPerBeat); got != 144000 {
		t.Fatal(got)
	}
}
