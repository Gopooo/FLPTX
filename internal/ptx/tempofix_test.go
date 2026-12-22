package ptx

import "testing"

func TestLeftoverTempo(t *testing.T) {
	ev := []TempoEvent{{0, 140}, {16 * TicksPerBeat, 120}}
	mk := func(at func(i int) float64) *PTXAudio {
		l := AudioLine{}
		for i := 0; i < 30; i++ {
			l.Clips = append(l.Clips, AudioClip{Start: int64(at(i) * 48000), Length: 100})
		}
		return &PTXAudio{SampleRate: 48000, Lines: []AudioLine{l}}
	}
	if b, ok := mk(func(i int) float64 { return 0.014 + float64(16+3*i)*60/140 }).LeftoverTempo(ev); !ok || b != 140 {
		t.Errorf("unused tempo change not seen: %v %v", b, ok)
	}
	if b, ok := mk(func(i int) float64 { return 0.014 + 16*60.0/140 + float64(3*i)*60/120 }).LeftoverTempo(ev); ok {
		t.Errorf("a real tempo change was dropped for %v", b)
	}
	if _, ok := mk(func(i int) float64 { return 7 + float64(i*i)*0.1373 }).LeftoverTempo(ev); ok {
		t.Error("free clips must not change the tempo")
	}
}
