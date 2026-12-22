package main

// The Info tab: everything found in the session, on four pages.

import (
	"github.com/alengaa/ptx-to-flp/internal/ptx"
	"github.com/alengaa/ptx-to-flp/internal/report"

	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const pageTakes = 3

var (
	infoPages   = []string{"Overview", "Mixer & plug-ins", "Audio files", "Unused takes"}
	showInfo    bool
	infoPage    int
	playNote    string // shown next to Play and Stop
	info        *ptx.Info
	withTakes   bool
	takeLines   map[int]string // file shown on each line of the takes page
	convertText string         // what the Convert tab shows, kept while the Info tab is open
)

// setWrap turns line wrapping of the result box off for tables: the box has to be made again.
func setWrap(wrap bool) {
	style := uint32(wsTabStop | wsVScroll | esMultiline | esAutoVScroll | esReadOnly)
	if !wrap {
		style |= 0x00100000 | esAutoHScroll // WS_HSCROLL
	}
	pDestroyWindow.Call(hResult)
	hResult = childOf(hMain, "EDIT", "", style, 0, idResult)
	hookResult()
	setFont(hResult, monoFont)
	darkScroll(hResult)
	pSendMessageW.Call(hResult, 0x00C5, 0, 0)
}

func switchTab() {
	setWrap(!showInfo)
	layout()
	switch {
	case showInfo:
		showInfoPage()
	case convertText == "" && strings.TrimSpace(getText(hEdit)) != "":
		extract()
	default:
		setText(hResult, convertText)
	}
}

func loadInfo() (err error) {
	playNote = ""
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("unexpected error: %v", r)
		}
	}()
	src, err := resolveSource(getText(hEdit))
	if err != nil {
		return err
	}
	dir := ""
	if src.folder != "" {
		dir, _ = ptx.FindSessionAudioDir(src.folder)
	} else {
		dir = ptx.FindAudioDir(src.ptxPath)
	}
	info, err = ptx.Inspect(src.ptxPath, dir)
	return err
}

func showInfoPage() {
	layout()
	if info == nil {
		setText(hResult, "Reading...")
		if err := loadInfo(); err != nil {
			info = nil
			setText(hResult, "Could not read the session:\n"+err.Error())
			return
		}
		convertText = ""
	}
	t := ""
	switch infoPage {
	case 0:
		t = report.Overview(info)
	case 1:
		t = report.Mixer(info)
	case 2:
		t = report.Files(info)
	case pageTakes:
		t, takeLines = report.TakesIndex(info)
		first := -1
		for l := range takeLines {
			if first < 0 || l < first {
				first = l
			}
		}
		setText(hResult, t)
		if first >= 0 {
			selectLine(first)
		}
		return
	}
	setText(hResult, t)
}

const (
	emSetSel       = 0x00B1
	emScrollCaret  = 0x00B7
	emLineIndex    = 0x00BB
	emLineLength   = 0x00C1
	emLineFromChar = 0x00C9

	sndAsync     = 0x0001
	sndNoDefault = 0x0002
	sndFilename  = 0x20000
)

var pPlaySound = syscall.NewLazyDLL("winmm.dll").NewProc("PlaySoundW")

// selectLine highlights a line, so that it is clear which take the Play button is about.
func selectLine(n int) {
	a, _, _ := pSendMessageW.Call(hResult, emLineIndex, uintptr(n), 0)
	l, _, _ := pSendMessageW.Call(hResult, emLineLength, a, 0)
	pSendMessageW.Call(hResult, emSetSel, a, a+l)
	pSendMessageW.Call(hResult, emScrollCaret, 0, 0)
	pSetFocus.Call(hResult) // the selection is only drawn with the focus
}

func setPlayNote(s string) {
	playNote = s
	pInvalidate.Call(hMain, 0, 0)
}

func saveInfo() {
	if info == nil {
		return
	}
	p := info.Path
	file := make([]uint16, 32768)
	copy(file, utf16.Encode([]rune(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))+" - report.txt")))
	filter := utf16.Encode([]rune("Text file (*.txt)\x00*.txt\x00\x00"))
	ofn := openFileName{hwndOwner: hMain, lpstrFilter: &filter[0], lpstrFile: &file[0], nMaxFile: uint32(len(file)),
		lpstrInitialDir: u16(filepath.Dir(p)), lpstrTitle: u16("Save the report"), lpstrDefExt: u16("txt"),
		flags: ofnPathMust | ofnHideRO | ofnExplorer | ofnOverwrite}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	if ok, _, _ := pGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn))); ok == 0 {
		return
	}
	out := syscall.UTF16ToString(file)
	txt := "\ufeff" + strings.ReplaceAll(report.Full(info, version), "\n", "\r\n")
	if err := os.WriteFile(out, []byte(txt), 0o644); err != nil {
		setText(hResult, "Could not save the report:\n"+err.Error())
		return
	}
	if cfg.OpenFolder {
		openInExplorer(out)
	}
}

// createWithTakes converts with every old and unused take added, muted, below the used tracks.
func createWithTakes() {
	if info == nil {
		return
	}
	keep := cfg
	cfg.OldTakes, cfg.Recover, cfg.AllTracks, cfg.Mixer, withTakes = true, true, true, false, true
	createFLP()
	cfg, withTakes = keep, false
}
