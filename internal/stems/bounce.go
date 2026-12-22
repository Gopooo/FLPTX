package stems

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/mp3"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

// way is what a track goes through to reach an output: the faders' saved positions added up,
// and whether something on the way is muted.
func way(m *ptx.Mixer, t int) (db float64, muted bool, hw string) {
	for d := 0; t >= 0 && d < 32; d++ {
		tr := m.Tracks[t]
		if len(tr.Outputs) == 0 {
			return db, true, ""
		}
		o := tr.Outputs[0]
		db += o.DB
		muted = muted || o.Muted
		if o.Target < 0 {
			hw = o.Bus
		}
		t = o.Target
	}
	// a master fader on that output (not its automation: FaderCurves has it)
	for _, tr := range m.Tracks {
		if strings.Contains(strings.ToLower(tr.Name), "master") && len(tr.Outputs) > 0 &&
			tr.Outputs[0].Target < 0 && tr.Outputs[0].Bus == hw && hw != "" {
			db += tr.Outputs[0].DB
		}
	}
	return db, muted, hw
}

// route lists the mixer tracks a track goes through: itself, its buses, and the master faders
// of the output it ends on.
func route(m *ptx.Mixer, t int) (r []int) {
	hw := ""
	for d := 0; t >= 0 && d < 32; d++ {
		r = append(r, t)
		if len(m.Tracks[t].Outputs) == 0 {
			return r
		}
		o := m.Tracks[t].Outputs[0]
		if t = o.Target; t < 0 {
			hw = o.Bus
		}
	}
	for i, tr := range m.Tracks {
		if hw != "" && strings.Contains(strings.ToLower(tr.Name), "master") && len(tr.Outputs) > 0 &&
			tr.Outputs[0].Target < 0 && tr.Outputs[0].Bus == hw && !slices.Contains(r, i) {
			r = append(r, i)
		}
	}
	return r
}

// panGains is Pro Tools' pan law (-3 dB in the centre): pan from -100 (left) to 100.
func panGains(p float64) (float64, float64) {
	a := (math.Max(-100, math.Min(100, p)) + 100) / 200 * math.Pi / 2
	return math.Cos(a), math.Sin(a)
}

// Bounce mixes the session into one stereo WAV in outDir: every playing track with its
// edits, clip gain, fades, Elastic Audio, fader levels and automation, pan and mutes, through
// its buses. No plug-ins, and no sends (reverb and delay returns), so the mix is dry.
func Bounce(ptxPath, audioDir, outDir, ext string, progress func(float64)) (Result, error) {
	if progress == nil {
		progress = func(float64) {}
	}
	au, err := ptx.ReadPTXAudio(ptxPath)
	if err != nil {
		return Result{}, err
	}
	if audioDir == "" {
		return Result{}, fmt.Errorf("no Audio Files folder found")
	}
	ts := tracks(au)
	if len(ts) == 0 {
		return Result{}, fmt.Errorf("no clips to mix")
	}
	var end int64
	for _, t := range ts {
		for _, l := range t.lines {
			for _, c := range l.Clips {
				if !c.Muted {
					end = max(end, c.Start+c.Length)
				}
			}
		}
	}
	end += int64(au.SampleRate) / 2
	sr := au.SampleRate
	m := au.Mixer
	byName := map[string]int{}
	if m != nil {
		for i, t := range m.Tracks {
			if _, ok := byName[t.Name]; !ok {
				byName[t.Name] = i
			}
		}
	}
	var missing, rate, silent []string
	cache := map[string]*wav.Sound{}
	var cacheOrder []string
	load := func(p string) *wav.Sound {
		if s, ok := cache[p]; ok {
			return s
		}
		s, err := wav.Read(p)
		if err != nil {
			s = nil
		}
		cache[p] = s
		cacheOrder = append(cacheOrder, p)
		if len(cacheOrder) > 6 {
			delete(cache, cacheOrder[0])
			cacheOrder = cacheOrder[1:]
		}
		return s
	}
	mix := make([]float32, 2*int(end))
	mixed := 0
	const blk = 32 // levels are worked out every 32 samples
	for ti, t := range ts {
		progress(float64(ti) / float64(len(ts)))
		static, muted := 0.0, false
		var curve ptx.Envelope
		var pans []ptx.Envelope
		pan := 0.0
		if i, ok := byName[t.name]; ok && m != nil {
			static, muted, _ = way(m, i)
			if c := flp.FaderCurves(m, t.lines[:1]); len(c) > 0 {
				curve = c[0]
			}
			if o := m.Tracks[i].Outputs; len(o) > 0 {
				pans, pan = o[0].PanAuto, o[0].Pan*100
			}
		}
		if muted {
			silent = append(silent, t.name)
			continue
		}
		buf, ch, _, placed := renderStem(t, audioDir, end, sr, load, &missing, &rate)
		if placed == 0 {
			continue
		}
		mixed++
		// the pan of each channel: a mono track by its pan, a stereo one hard left and right
		chPan := func(q int, at int64) float64 {
			if pans != nil {
				return linear(pans[min(q, len(pans)-1)], at)
			}
			if ch == 1 {
				return pan
			}
			return []float64{-100, 100}[q]
		}
		for s := 0; s < int(end); s += blk {
			db := static
			if curve != nil {
				db += curve.At(int64(s))
			}
			if db <= -143 {
				continue
			}
			g := math.Pow(10, db/20)
			for q := 0; q < ch; q++ {
				gl, gr := panGains(chPan(q, int64(s)))
				fl, fr := float32(g*gl), float32(g*gr)
				for i := s; i < min(s+blk, int(end)); i++ {
					v := buf[i*ch+q]
					mix[2*i] += v * fl
					mix[2*i+1] += v * fr
				}
			}
		}
	}
	progress(1)
	if mixed == 0 {
		return Result{}, fmt.Errorf("none of the audio files were found in %s", audioDir)
	}
	peak := 0.0
	for _, v := range mix {
		peak = math.Max(peak, math.Abs(float64(v)))
	}
	trim := 0.0
	if lim := math.Pow(10, -1.0/20); peak > lim { // keep 1 dB of headroom rather than clip
		trim = 20 * math.Log10(lim/peak)
		g := float32(lim / peak)
		for i := range mix {
			mix[i] *= g
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return Result{}, err
	}
	out := filepath.Join(outDir, BounceName(ptxPath, outDir, ext))
	if err := saveMix(out, sr, mix); err != nil {
		return Result{}, err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "BOUNCE: %s\n%s, %d Hz, %s, %d tracks\n\n", out, ptx.FormatClock(float64(end)/float64(sr)), sr, map[bool]string{true: "MP3 320 kbps", false: "24-bit stereo"}[ext == ".mp3"], mixed)
	sb.WriteString("Like Pro Tools without its plug-ins: edits, clip gain, fades, Elastic Audio, fader levels and\nautomation, pan and mutes are in; effects and sends (reverb, delay) are not, so the mix is dry.\n")
	if trim < 0 {
		fmt.Fprintf(&sb, "The tracks add up louder than full scale without the session's compressors and limiters:\nthe whole mix was turned down by %.1f dB.\n", -trim)
	}
	if len(silent) > 0 {
		fmt.Fprintf(&sb, "\nMuted in the session, left out: %s\n", strings.Join(silent, ", "))
	}
	if len(missing) > 0 {
		fmt.Fprintf(&sb, "\n%d clips left out, their audio file is missing:\n", len(missing))
		for i, x := range uniq(missing) {
			if i == 15 {
				sb.WriteString("  ...\n")
				break
			}
			sb.WriteString("  " + x + "\n")
		}
	}
	if len(rate) > 0 {
		fmt.Fprintf(&sb, "\nWARNING: %d files are not at the session's %d Hz and may play at the wrong speed.\n", len(uniq(rate)), sr)
	}
	return Result{Dir: outDir, Files: []string{out}, Text: sb.String()}, nil
}

func linear(e ptx.Envelope, p int64) float64 {
	if len(e) == 0 {
		return 0
	}
	lo, hi := 0, len(e)
	for lo < hi {
		mid := (lo + hi) / 2
		if e[mid].At > p {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	switch {
	case lo == 0:
		return e[0].DB
	case lo == len(e):
		return e[len(e)-1].DB
	}
	a, b := e[lo-1], e[lo]
	if b.At == a.At {
		return b.DB
	}
	return a.DB + (b.DB-a.DB)*float64(p-a.At)/float64(b.At-a.At)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// BounceName is the file name for a bounce into dir: the name of the session's last bounce in Pro Tools when
// the session kept one, the session's name otherwise. It never names a file that is already there.
func BounceName(ptxPath, dir, ext string) string {
	name := fileName(strings.TrimSuffix(filepath.Base(ptxPath), filepath.Ext(ptxPath))) + " - bounce"
	if b, ok := ptx.ReadLastBounce(ptxPath); ok {
		n := b.Name
		switch strings.ToLower(filepath.Ext(n)) {
		case ".wav", ".mp3", ".aif", ".aiff", ".m4a":
			n = n[:len(n)-len(filepath.Ext(n))]
		}
		name = fileName(n)
	}
	out := name + ext
	for n := 2; fileExists(filepath.Join(dir, out)); n++ {
		out = fmt.Sprintf("%s (%d)%s", name, n, ext)
	}
	return out
}

// saveMix writes a stereo mix as a 24-bit WAV, or as an MP3 when the name ends that way.
func saveMix(out string, rate int, mix []float32) error {
	if strings.EqualFold(filepath.Ext(out), ".mp3") {
		return mp3.Write(out, rate, mix, nil)
	}
	return wav.Write24(out, rate, 2, mix)
}
