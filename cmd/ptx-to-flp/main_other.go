//go:build !windows

package main

import (
	"github.com/alengaa/ptx-to-flp/internal/flp"
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/report"
	"github.com/alengaa/ptx-to-flp/internal/stems"

	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// Command-line stand-in so the logic can be tested off Windows.
// usage: ptx-to-flp <file.ptx | project folder> [bar N] [lines N] [recover 1] [fades 1] [disk 1] [out file.flp] [audio dir]
func main() {
	if len(os.Args) < 2 {
		fmt.Println("ptx-to-flp", version)
		fmt.Println("usage: ptx-to-flp <file.ptx | project folder> [bar N] [lines N] [recover 1] [fades 1] [disk 1] [out file.flp] [audio dir]")
		os.Exit(2)
	}
	ptxPath, _, err := ptx.ResolveSessionInput(os.Args[1])
	if err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}
	if len(os.Args) > 4 && os.Args[2] == "bounce" { // bounce AUDIODIR OUTDIR
		r, err := stems.Bounce(ptxPath, os.Args[3], os.Args[4], ".wav", nil)
		if err != nil {
			fmt.Println("Error:", err)
			os.Exit(1)
		}
		fmt.Print(r.Text)
		return
	}
	if len(os.Args) > 4 && os.Args[2] == "stems" { // stems AUDIODIR OUTDIR
		r, err := stems.Export(ptxPath, os.Args[3], os.Args[4], nil, nil)
		if err != nil {
			fmt.Println("Error:", err)
			os.Exit(1)
		}
		fmt.Print(r.Text)
		return
	}
	if len(os.Args) > 2 && os.Args[2] == "info" {
		dir := ""
		if len(os.Args) > 3 {
			dir = os.Args[3]
		}
		in, err := ptx.Inspect(ptxPath, dir)
		if err != nil {
			fmt.Println("Error:", err)
			os.Exit(1)
		}
		fmt.Print(report.Full(in, version))
		return
	}
	folder := ""
	if st, e := os.Stat(os.Args[1]); e == nil && st.IsDir() {
		folder = os.Args[1]
		fmt.Println("Project folder mode: using", ptxPath)
	}
	res, err := ptx.ExtractTempo(ptxPath)
	if err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}
	fmt.Print(res.Format())
	bar, lines, out, dir := 1, 0, "", ""
	var rec, fades, disk bool
	bpm := 0.0
	samples := ""
	render := ""
	vdelay := 0.0
	clips := false
	used, nomix := false, false
	plugins := flp.PluginsMixed
	for i := 2; i+1 < len(os.Args); i += 2 {
		v := os.Args[i+1]
		switch os.Args[i] {
		case "bar":
			bar, _ = strconv.Atoi(v)
		case "lines":
			lines, _ = strconv.Atoi(v)
		case "recover":
			rec = v == "1"
		case "fades":
			fades = v == "1"
		case "disk":
			disk = v == "1"
		case "bpm":
			bpm, _ = strconv.ParseFloat(v, 64)
		case "clipsonly":
			clips = v == "1"
		case "voicedelay":
			vdelay, _ = strconv.ParseFloat(v, 64)
		case "used":
			used = v == "1"
		case "plugins": // mixed, fl or same
			plugins = flp.ParsePluginMode(v)
		case "mixer":
			nomix = v == "0"
		case "samples": // write this folder in the sample paths instead of the audio dir
			samples = v
		case "render":
			render = v
		case "out":
			out = v
		case "audio":
			dir = v
		}
	}
	if out == "" {
		return
	}
	if dir == "" && folder != "" {
		dir, _ = ptx.FindSessionAudioDir(folder)
	}
	o := flp.BuildOptions{Events: res.Events, StartBar: bar, Lines: lines, AudioDir: dir, RecoverTakes: rec, UsedOnly: used, NoMixer: nomix, VoiceDelayMS: vdelay, ClipsOnly: clips, Plugins: plugins}
	if dir != "" {
		au, err := ptx.ReadPTXAudioOpts(ptxPath, ptx.ReadOptions{IncludeFades: fades})
		if err != nil && (au == nil || !(disk && folder != "")) {
			fmt.Println("Audio:", err)
			os.Exit(1)
		}
		if disk && folder != "" {
			added, skipped, e := ptx.AddDiskTakes(au, dir)
			fmt.Printf("WAVs not in the .ptx: %d added, %d skipped (%v)\n", added, len(skipped), e)
			for _, s := range skipped {
				fmt.Println("  skipped", s.Name+":", s.Reason)
			}
			o.AddDiskTakes = true
		}
		o.Audio = au
		if t := res.Events; len(t) == 1 && bpm == 0 {
			if g, ok := au.GuessTempo(t[0].BPM); ok {
				fmt.Printf("Clips do not follow the session tempo (%v); using %v BPM\n", t[0].BPM, g)
				bpm = g
			}
		}
		if g, ok := au.LeftoverTempo(res.Events); ok && bpm == 0 {
			fmt.Printf("Tempo changes in the session are not used by the clips; using %v BPM\n", g)
			bpm = g
		}
		if bpm > 0 {
			o.Events = []ptx.TempoEvent{{Ticks: 0, BPM: bpm}}
		}
	}
	o.RenderDir = render
	if samples != "" {
		o.PathFor = func(_ int, found string) string {
			if samples == "-" { // bare file names: the .flp goes into the audio folder
				return filepath.Base(found)
			}
			return samples + "\\" + filepath.Base(found)
		}
	}
	b, rep, err := flp.BuildFLPFull(o)
	fmt.Print(rep)
	if err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}
	os.WriteFile(out, b, 0o644)
	fmt.Println("wrote", out, len(b), "bytes")
}
