// ptxmake writes a demonstration session with sounds of its own, to open in Pro Tools.
package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/wav"
)

const sr = 48000

func main() {
	dir := os.Args[1]
	audio := filepath.Join(dir, "Audio Files")
	if err := os.MkdirAll(audio, 0o755); err != nil {
		panic(err)
	}
	bpm := 140.0
	beat := 60 / bpm * sr
	bar := int64(math.Round(4 * beat))
	n := int(8 * bar)
	drums, bass, lead := make([]float32, 2*n), make([]float32, n), make([]float32, n)
	seed := uint32(1)
	for i := 0; i < n; i++ {
		seed = seed*1664525 + 1013904223
		noise := float64(int32(seed)) / (1 << 31)
		p := float64(i) / beat
		k := math.Mod(p, 2) / 2 * 60 / bpm * 2
		kick := math.Sin(2*math.Pi*(50*k+18*(1-math.Exp(-k*30)))) * math.Exp(-k*7)
		h := math.Mod(p*2, 1) / 2 * 60 / bpm
		hat := noise * math.Exp(-h*60) * .2
		s := math.Mod(p+1, 2) * 60 / bpm
		clap := noise * math.Exp(-s*18) * .35
		drums[2*i] = float32(.6*kick + .3*hat + .5*clap)
		drums[2*i+1] = float32(.6*kick + hat + .5*clap)
		note := []float64{55, 55, 65.41, 49}[int(p/8)%4]
		b := math.Mod(p, 1) * 60 / bpm
		bass[i] = float32(.4 * math.Sin(2*math.Pi*note*float64(i)/sr) * math.Exp(-b*3))
		f := []float64{440, 523.25, 659.25, 523.25, 783.99, 659.25, 523.25, 493.88}[int(p*2)%8]
		e := math.Mod(p*2, 1) / 2 * 60 / bpm
		lead[i] = float32(.25 * math.Sin(2*math.Pi*f*float64(i)/sr) * math.Exp(-e*8) * math.Min(1, e*400))
	}
	ns := ptx.NewSession{Name: os.Args[2], Folder: os.Args[3], BPM: bpm}
	for _, f := range []struct {
		name string
		ch   int
		d    []float32
	}{{"Drums.wav", 2, drums}, {"Bass.wav", 1, bass}, {"Lead.wav", 1, lead}} {
		p := filepath.Join(audio, f.name)
		if err := wav.Write24(p, sr, f.ch, f.d); err != nil {
			panic(err)
		}
		id, err := ptx.NumberWAV(p, map[ptx.FileID]bool{})
		if err != nil {
			panic(err)
		}
		w, err := wav.Open(p)
		if err != nil {
			panic(err)
		}
		bits, _, at := w.Layout()
		ns.Files = append(ns.Files, ptx.NewFile{Name: f.name, Rate: w.Rate, Channels: w.Channels, Bits: bits, Frames: w.Frames, DataAt: at, Time: time.Now(), ID: id})
	}
	ns.Tracks = []ptx.NewTrack{
		{Name: "FLPTX DRUMS", Stereo: true, Clips: []ptx.NewClip{{File: 0, Start: 0, Length: 8 * bar}, {File: 0, Start: 8 * bar, Length: 8 * bar}}},
		{Name: "FLPTX BASS", DB: -3, Clips: []ptx.NewClip{{File: 1, Start: 2 * bar, Offset: 2 * bar, Length: 6 * bar}, {File: 1, Start: 8 * bar, Length: 8 * bar}}},
		{Name: "FLPTX LEAD", DB: -6, Pan: -.5, Clips: []ptx.NewClip{{File: 2, Start: 4 * bar, Length: 2 * bar}, {File: 2, Start: 8 * bar, Offset: 2 * bar, Length: 2 * bar}, {File: 2, Start: 12 * bar, Length: 4 * bar}}},
		{Name: "FLPTX MUTED", Muted: true, Clips: []ptx.NewClip{{File: 2, Start: 0, Length: 4 * bar}}},
	}
	if err := ptx.WriteSession(filepath.Join(dir, os.Args[2]+".ptx"), ns); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
