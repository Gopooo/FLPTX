// ptxtest makes changed copies of a session, to find out what Pro Tools accepts from a file it did not write.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
)

func main() {
	if len(os.Args) != 5 {
		fmt.Println("ptxtest SESSION TRACK FOLDER OTHER-TRACK")
		os.Exit(2)
	}
	in, track, dir := os.Args[1], os.Args[2], os.Args[3]
	rename := func(d []byte) ([]ptx.Splice, error) { return ptx.RenameTrack(d, track, "FLPTX RENAMED THIS TRACK") }
	move := func(d []byte) ([]ptx.Splice, error) { return ptx.ShiftClip(d, track, 0, 7200000, false) }
	add := func(d []byte) ([]ptx.Splice, error) { return ptx.ShiftClip(d, track, 0, 7200000, true) }
	for _, t := range []struct {
		name string
		f    func([]byte) ([]ptx.Splice, error)
	}{{"Test 5 - clip moved in order", move}, {"Test 6 - clip added in the middle", func(d []byte) ([]ptx.Splice, error) {
		return ptx.ShiftClip(d, os.Args[4], 0, 624000, true)
	}}, {"Test 7 - all at once", func(d []byte) ([]ptx.Splice, error) {
		a, err := rename(d)
		if err != nil {
			return nil, err
		}
		b, err := move(d)
		if err != nil {
			return nil, err
		}
		c, err := ptx.ShiftClip(d, os.Args[4], 0, 624000, true)
		return append(append(a, b...), c...), err
	}}, {"Test 1 - track renamed", rename}, {"Test 2 - clip moved", move}, {"Test 3 - clip added", add},
		{"Test 4 - renamed and clip added", func(d []byte) ([]ptx.Splice, error) {
			a, err := rename(d)
			if err != nil {
				return nil, err
			}
			b, err := add(d)
			return append(a, b...), err
		}}} {
		if err := ptx.RewriteFile(in, filepath.Join(dir, t.name+".ptx"), t.f); err != nil {
			fmt.Println(t.name, err)
			os.Exit(1)
		}
	}
}
