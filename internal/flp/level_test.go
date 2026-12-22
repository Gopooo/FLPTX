package flp

import (
	"math"
	"testing"
)

// What FL Studio 21 shows for its volume knobs.
func TestLevels(t *testing.T) {
	for _, x := range []struct{ v, db float64 }{{1800, -27.9}, {12800, 0}, {16000, 5.6}} {
		if d := flDB(x.v); math.Abs(d-x.db) > .06 {
			t.Errorf("%g: %.2f dB, not %.1f", x.v, d, x.db)
		}
	}
	for db := -60.0; db <= 5.5; db += .5 {
		if d := flDB(float64(flLevel(db))); math.Abs(d-db) > .1 {
			t.Errorf("%.1f dB comes back as %.2f", db, d)
		}
	}
}
