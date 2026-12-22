package ptx

import "testing"

func TestInfoHelpers(t *testing.T) {
	if reverse4("wTSVVAAUUAAV") != "VSTwUAAVVAAU" {
		t.Fatal(reverse4("wTSVVAAUUAAV"))
	}
	got := pascalStrings([]byte{9, 9, 3, 0, 0, 0, 'a', 'b', 'c', 2, 0, 0, 0, 'd', 'e'})
	if len(got) != 2 || got[0] != "abc" || got[1] != "de" {
		t.Fatal(got)
	}
	if !macTime(0).IsZero() || macTime(3646355443).Year() != 2019 {
		t.Fatal("time", macTime(3646355443))
	}
}
