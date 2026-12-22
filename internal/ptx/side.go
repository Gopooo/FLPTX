package ptx

import (
	"encoding/json"
	"os"
	"time"
)

// Side is what a session made from another program's project cannot hold itself. It is a file next to the
// session, "<name>.ptx.json", that the readers of this package add to what they find.
type Side struct {
	App, Version, File string
	To                 map[string]string // the bus each track goes to, by name
	Buses              []SideBus
	Master             SideBus
	Created            map[string]time.Time  // by the name of the sound in the session
	Notes              []string              // what was left out
	Absent             []string              // sounds that were not found or could not be read, with why
	Needs              []string              // instruments only the other program can play
	Played             map[string][]SideNote // by the name of the sound in the session
	Silent             map[string]bool       // sounds that are only there to show the notes
	Sources            map[string]time.Time  // the files the sounds come from
}

// SideNote is a note in the sound of a channel that plays notes. Times are samples from the start of the file.
type SideNote struct {
	S, L int64 // start, length
	K, V int   // key (60 is C5 in FL Studio), velocity up to 127
}

// SideBus is a mixer track that tracks go through.
type SideBus struct {
	Name    string
	DB      float64
	Off     bool
	Plugins []SidePlugin
}

// SidePlugin is an effect of a track.
type SidePlugin struct {
	Name     string
	Off      bool
	Settings []Setting
}

// MasterTrack is the name of the strip every track goes through in such a session.
const MasterTrack = "Master"

// WriteSide writes the file for a session.
func WriteSide(session string, s Side) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(session+".json", b, 0o644)
}

// ReadSide reads it; nil when there is none.
func ReadSide(session string) *Side {
	b, err := os.ReadFile(session + ".json")
	if err != nil {
		return nil
	}
	s := &Side{}
	if json.Unmarshal(b, s) != nil || s.App == "" {
		return nil
	}
	return s
}

func (s *Side) addTo(au *PTXAudio) {
	if au == nil || au.Mixer == nil {
		return
	}
	list := func(l []SidePlugin) (out []Plugin) {
		for _, p := range l {
			out = append(out, Plugin{Title: p.Name, Name: p.Name, Active: !p.Off, Settings: p.Settings})
		}
		return out
	}
	own := len(au.Mixer.Tracks)
	at := map[string]int{MasterTrack: own + len(s.Buses)}
	for i, b := range s.Buses {
		at[b.Name] = own + i
	}
	for i := range au.Mixer.Tracks {
		if t := &au.Mixer.Tracks[i]; len(t.Outputs) > 0 {
			to := s.To[t.Name]
			if to == "" {
				to = MasterTrack
			}
			t.Outputs[0].Target, t.Outputs[0].Bus = at[to], to
		}
	}
	for _, b := range s.Buses {
		au.Mixer.Tracks = append(au.Mixer.Tracks, MixTrack{Name: b.Name, Plugins: list(b.Plugins), Outputs: []Output{{Bus: MasterTrack, Target: at[MasterTrack], DB: b.DB, Muted: b.Off}}})
	}
	au.Mixer.Tracks = append(au.Mixer.Tracks, MixTrack{Name: MasterTrack, Plugins: list(s.Master.Plugins), Outputs: []Output{{Bus: "Speakers", Target: -1, DB: s.Master.DB, Muted: s.Master.Off}}})
}

func (s *Side) describe(in *Info) {
	in.App, in.Version, in.System, in.Path = s.App, s.Version, "", s.File
	in.Paths, in.Bounce, in.Dates = nil, LastBounce{}, nil
	if st, err := os.Stat(s.File); err == nil {
		in.Dates = append(in.Dates, st.ModTime())
	}
	for i := range in.Files {
		in.Files[i].Created = s.Created[in.Files[i].Name]
	}
	in.Side = s
}
