package main

// A double click on a file of the Unused takes page opens it in the usual player.

import (
	"github.com/alengaa/ptx-to-flp/internal/ptx"

	"syscall"
)

const (
	gwlpWndProc     = -4
	wmLButtonDblClk = 0x0203
	emCharFromPos   = 0x00D7
)

var (
	pSetWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	pCallWindowProc   = user32.NewProc("CallWindowProcW")
	resultProc        uintptr // the text box's own window procedure
	resultHook        = syscall.NewCallback(resultWndProc)
)

// hookResult routes the text box's messages through resultWndProc. The box is made again when
// the page changes, so this runs after each creation.
func hookResult() {
	gwl := gwlpWndProc
	old, _, _ := pSetWindowLongPtr.Call(hResult, uintptr(gwl), resultHook)
	if old != resultHook {
		resultProc = old
	}
}

func resultWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	r, _, _ := pCallWindowProc.Call(resultProc, hwnd, msg, wparam, lparam)
	if uint32(msg) == wmLButtonDblClk && showInfo && infoPage == pageTakes {
		pos, _, _ := pSendMessageW.Call(hwnd, emCharFromPos, 0, lparam)
		openTake(int(pos >> 16 & 0xffff))
	}
	return r
}

// openTake opens the file of a line of the takes page with the program Windows uses for it.
func openTake(line int) {
	name, ok := takeLines[line]
	if !ok || info == nil {
		return
	}
	selectLine(line)
	p := ""
	if info.AudioDir != "" {
		p = ptx.FindAudioFile(info.AudioDir, name)
	}
	if p == "" {
		setPlayNote("File not found: " + name)
		return
	}
	pPlaySound.Call(0, 0, 0)
	setPlayNote("Opened in your player: " + name)
	shellOpen(p)
}
