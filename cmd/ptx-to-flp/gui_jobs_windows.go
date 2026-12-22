package main

// Work that takes time (building a project, writing the volume copies, unpacking a zip, a whole
// folder of sessions) runs on its own goroutine. It talks to the window only through posted
// messages, so the window keeps answering and shows the progress in the main button.

import (
	"github.com/alengaa/ptx-to-flp/internal/convert"
	"github.com/alengaa/ptx-to-flp/internal/ptx"

	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	wmAppProgress = 0x8002 // wParam: progress in tenths of a percent
	wmAppDone     = 0x8003
)

var (
	busy      bool
	busyLabel string
	progress  int // 0..1000
	doneMu    sync.Mutex
	doneFn    func() // runs on the window's thread when the work ends
)

// runBG starts work in the background. It returns what to do on the window's thread at the end.
func runBG(label string, work func(step func(float64)) func()) {
	if busy {
		return
	}
	busy, busyLabel, progress = true, label, 0
	pInvalidate.Call(hMain, 0, 0)
	go func() {
		var after func()
		defer func() {
			if r := recover(); r != nil {
				msg := fmt.Sprintf("Unexpected error: %v", r)
				after = func() { setText(hResult, msg) }
			}
			doneMu.Lock()
			doneFn = after
			doneMu.Unlock()
			pPostMessage.Call(hMain, wmAppDone, 0, 0)
		}()
		after = work(func(f float64) {
			pPostMessage.Call(hMain, wmAppProgress, uintptr(max(0, min(1000, int(f*1000)))), 0)
		})
	}()
}

// jobMessage handles the messages of runBG on the window's thread.
func jobMessage(msg, wparam uintptr) bool {
	switch uint32(msg) {
	case wmAppProgress:
		if p := int(wparam); p != progress {
			progress = p
			pInvalidate.Call(hMain, 0, 0)
		}
		return true
	case wmAppDone:
		busy = false
		doneMu.Lock()
		f := doneFn
		doneFn = nil
		doneMu.Unlock()
		pInvalidate.Call(hMain, 0, 0)
		if f != nil {
			f()
		}
		return true
	}
	return false
}

// settingsFromWindow reads the number boxes of the menu into cfg.
func settingsFromWindow() {
	if n, err := strconv.Atoi(strings.TrimSpace(getText(hBar))); err == nil && n >= 1 {
		cfg.StartBar = n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(getText(hLines))); err == nil && n >= 0 {
		cfg.Lines = n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(getText(hDelay))); err == nil {
		cfg.VoiceDelayMS = n
	}
}

func saveSettings() {
	if hBar != 0 {
		settingsFromWindow()
	}
	convert.SaveSettings(convert.SettingsPath(), cfg)
}

func shellOpen(p string) {
	pShellExec.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(p))), 0, 0, 1)
}

// askSave asks where to save the project.
func askSave(def, dir string) (string, bool) {
	file := make([]uint16, 32768)
	copy(file, utf16.Encode([]rune(def)))
	filter := utf16.Encode([]rune("FL Studio project (*.flp)\x00*.flp\x00\x00"))
	ofn := openFileName{hwndOwner: hMain, lpstrFilter: &filter[0], lpstrFile: &file[0], nMaxFile: uint32(len(file)),
		lpstrInitialDir: u16(dir), lpstrTitle: u16("Save the FL Studio project"), lpstrDefExt: u16("flp"),
		flags: ofnPathMust | ofnHideRO | ofnExplorer | ofnOverwrite}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	if ok, _, _ := pGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn))); ok == 0 {
		return "", false
	}
	return syscall.UTF16ToString(file), true
}

// createFLP converts the session in the field. Questions are asked first, on this thread; the
// work then runs in the background.
func createFLP() {
	if busy {
		return
	}
	src, err := resolveSource(getText(hEdit))
	if err != nil {
		setText(hResult, err.Error())
		return
	}
	settingsFromWindow()
	s := cfg
	stem := strings.TrimSuffix(filepath.Base(src.ptxPath), filepath.Ext(src.ptxPath))
	def := stem + s.Suffix()
	if withTakes {
		def = stem + " - with unused takes.flp"
	}
	out, ok := askSave(def, filepath.Dir(src.ptxPath))
	if !ok {
		return
	}
	dir := convert.AudioDirFor(src.ptxPath, src.folder)
	if dir == "" {
		dir = pickFolder("No Audio Files folder found. Choose the folder with the WAV files:")
	}
	job := convert.Job{PTX: src.ptxPath, Folder: src.folder, AudioDir: dir, Out: out, Note: src.note}
	if src.folder != "" && dir != "" {
		if _, how := ptx.FindSessionAudioDir(src.folder); how != "" {
			job.Note += "Audio read from the " + how + ".\n\n"
		}
	}
	setText(hResult, "Creating the project...")
	runBG("Creating", func(step func(float64)) func() {
		r := convert.Run(job, s, step)
		return func() {
			convertText = r.Text
			setText(hResult, r.Text)
			if r.Flp == "" {
				return
			}
			if s.OpenFL {
				shellOpen(r.Flp)
			}
			if s.OpenFolder {
				openInExplorer(r.Flp)
			}
		}
	})
}

// convertFolder converts every session found in a folder, each next to its .ptx, with no
// questions.
func convertFolder() {
	if busy {
		return
	}
	root := pickFolder("Choose a folder: every Pro Tools session in it is converted")
	if root == "" {
		return
	}
	list, err := convert.FindSessions(root)
	if err != nil {
		setText(hResult, "Nothing to convert in\n"+root+":\n"+err.Error())
		return
	}
	settingsFromWindow()
	s := cfg
	mode := "Tracks + effects"
	if !s.Mixer {
		mode = "Tracks only"
	}
	q := fmt.Sprintf("%d sessions found. Convert them all (%s)?\n\nEach FL Studio project is saved next to its session.", len(list), mode)
	if r, _, _ := pMessageBoxW.Call(hMain, uintptr(unsafe.Pointer(u16(q))), uintptr(unsafe.Pointer(u16(appTitle()))), 0x24); r != 6 {
		return
	}
	setText(hResult, fmt.Sprintf("Converting %d sessions...", len(list)))
	runBG("Converting", func(step func(float64)) func() {
		var sb strings.Builder
		okN := 0
		fmt.Fprintf(&sb, "FOLDER: %s\n%d sessions, %s\n\n", root, len(list), mode)
		var details strings.Builder
		for i, p := range list {
			folder := filepath.Dir(p)
			out := strings.TrimSuffix(p, filepath.Ext(p)) + s.Suffix()
			job := convert.Job{PTX: p, Folder: folder, AudioDir: convert.AudioDirFor(p, folder), Out: out}
			r := convert.Run(job, s, func(f float64) { step((float64(i) + f) / float64(len(list))) })
			rel, _ := filepath.Rel(root, p)
			if r.Flp != "" && strings.Contains(r.Text, "No audio added") {
				fmt.Fprintf(&sb, "  NO AUDIO  %s  (tempo only: its WAV files were not found)\n", rel)
			} else if r.Flp != "" {
				okN++
				fmt.Fprintf(&sb, "  OK        %s\n", rel)
			} else {
				fmt.Fprintf(&sb, "  FAILED    %s\n", rel)
			}
			fmt.Fprintf(&details, "%s\n%s\n%s\n", strings.Repeat("=", 70), rel, r.Text)
		}
		text := fmt.Sprintf("%d of %d sessions converted.\n\n", okN, len(list)) + sb.String() + "\n" + details.String()
		return func() {
			setText(hResult, text)
			convertText = text
			if s.OpenFolder {
				shellOpen(root)
			}
		}
	})
}

// openZip unpacks a zipped session in the background, then reads it like a project folder.
func openZip(p string) {
	setText(hResult, "Unpacking "+filepath.Base(p)+"...")
	runBG("Unpacking", func(step func(float64)) func() {
		dir, err := convert.OpenZip(p)
		return func() {
			if err != nil {
				setText(hResult, "Could not use the zip:\n"+err.Error())
				return
			}
			setText(hEdit, dir)
			extract()
		}
	})
}

func isZip(p string) bool {
	return strings.EqualFold(filepath.Ext(strings.Trim(strings.TrimSpace(p), "\"")), ".zip")
}

func loadSettings() {
	cfg = convert.LoadSettings(convert.SettingsPath())
	if _, err := os.Stat(convert.SettingsPath()); err != nil {
		cfg = convert.Defaults()
	}
}
