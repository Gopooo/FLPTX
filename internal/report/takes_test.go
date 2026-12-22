package report

import (
	"strings"
	"testing"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

func TestTakesIndex(t *testing.T) {
	in := &ptx.Info{AudioDir: "x", Unknown: []string{"lost.wav"}, Files: []ptx.FileInfo{
		{Name: "old.wav", Usage: ptx.OldTake}, {Name: "a.wav", Usage: ptx.Unused}, {Name: "b.wav", Usage: ptx.Unused}, {Name: "used.wav", Usage: ptx.InUse}}}
	s, at := TakesIndex(in)
	if len(at) != 4 {
		t.Fatalf("%d files indexed, want 4", len(at))
	}
	l := strings.Split(s, "\n")
	for n, name := range at {
		if !strings.Contains(l[n], name) {
			t.Errorf("line %d is %q, want %s", n, l[n], name)
		}
	}
}
