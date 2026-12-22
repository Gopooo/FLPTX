package ptx

import (
	"strings"
	"testing"
)

func TestApplyFades(t *testing.T) {
	c := []AudioClip{{Start: 0, Length: 1000}, {Start: 1000, Length: 1000}, {Start: 5000, Length: 100}}
	applyFades(c, []fadeRef{{0, fadeDef{300, 3}}, {1000, fadeDef{200, 1}}, {2000, fadeDef{400, 2}}, {5000, fadeDef{80, 3}}, {5100, fadeDef{80, 2}}}, 50)
	want := [][2]int64{{300, 50}, {50, 400}, {80, 20}}
	for i, w := range want {
		if c[i].FadeIn != w[0] || c[i].FadeOut != w[1] {
			t.Errorf("clip %d: fades %d/%d, want %v", i, c[i].FadeIn, c[i].FadeOut, w)
		}
	}
}

func TestDamagedSession(t *testing.T) {
	raw := []byte("\x030010111100101" + strings.Repeat("a b\n", 20000))
	if _, err := decryptPTX(raw); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("got %v", err)
	}
}
