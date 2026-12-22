package report

import "github.com/alengaa/ptx-to-flp/internal/ptx"

// FileRow is one audio file of the session, for the Audio files page.
type FileRow struct {
	Name, Status           string // status: used, old take, unused, or unknown to the session
	Length, Heard, Created string
	Where                  string
	Missing                bool
}

// FileRows lists the audio files, then those of the folder the session does not know.
func FileRows(in *ptx.Info) []FileRow {
	var out []FileRow
	for _, f := range in.Files {
		r := FileRow{Name: f.Name, Status: map[ptx.Usage]string{ptx.InUse: "used", ptx.OldTake: "old take", ptx.Unused: "unused"}[f.Usage],
			Length: clock(f.Seconds), Created: date(f), Where: where(f), Missing: f.Missing}
		if f.Usage == ptx.InUse {
			r.Heard = clock(f.Heard)
		}
		out = append(out, r)
	}
	for _, n := range in.Unknown {
		out = append(out, FileRow{Name: n, Status: "unknown", Where: "in the folder, not in the session"})
	}
	return out
}
