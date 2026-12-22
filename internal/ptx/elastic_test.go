package ptx

import (
	"math"
	"testing"
)

func TestApplyElastic(t *testing.T) {
	const sr = 48000
	bar150, bar154 := int64(4*60*sr/150), int64(math.Round(4*60*sr/154.0))
	beat := func(srcBars, atBars, bars int64) AudioClip {
		return AudioClip{File: "Beat - 150BPM.wav", SrcOffset: srcBars * bar150, Start: atBars * bar154, Length: bars * bar150}
	}
	lines := []AudioLine{{Clips: []AudioClip{beat(0, 0, 8), beat(8, 8, 8)}}, {Clips: []AudioClip{{File: "vox.wav", Start: 5, Length: sr}}}}
	got := applyElastic(lines, []TempoEvent{{BPM: 154}}, sr)
	if len(got) != 1 || math.Abs(got[0].Ratio-150.0/154) > 1e-9 || got[0].Clips != 2 {
		t.Fatalf("%+v", got)
	}
	c := lines[0].Clips[1]
	if math.Abs(float64(c.Length-8*bar154)) > 2 || math.Abs(float64(c.SrcSpan()-8*bar150)) > 2 {
		t.Fatal(c.Length, c.SrcSpan())
	}
	if lines[1].Clips[0].Stretch != 0 {
		t.Fatal("vocal stretched")
	}
	// the same clips with no tempo in the name and one pair only: not enough to be sure
	lines = []AudioLine{{Clips: []AudioClip{beat(0, 0, 8), beat(8, 8, 8)}}}
	for i := range lines[0].Clips {
		lines[0].Clips[i].File = "beat.wav"
	}
	if got := applyElastic(lines, []TempoEvent{{BPM: 154}}, sr); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}
