package main

// Dark, flat look for the window: everything except the two text boxes is drawn here with
// GDI (double buffered), plus the hamburger options pop-out.

import (
	"fmt"
	"github.com/alengaa/ptx-to-flp/internal/convert"
	"strconv"

	"strings"
	"syscall"
	"unsafe"
)

var (
	gdi          = syscall.NewLazyDLL("gdi32.dll")
	dwmapi       = syscall.NewLazyDLL("dwmapi.dll")
	uxtheme      = syscall.NewLazyDLL("uxtheme.dll")
	pBeginPaint  = user32.NewProc("BeginPaint")
	pEndPaint    = user32.NewProc("EndPaint")
	pFillRect    = user32.NewProc("FillRect")
	pInvalidate  = user32.NewProc("InvalidateRect")
	pSetCapture  = user32.NewProc("SetCapture")
	pRelCapture  = user32.NewProc("ReleaseCapture")
	pGetCursor   = user32.NewProc("GetCursorPos")
	pScreenToCl  = user32.NewProc("ScreenToClient")
	pClientToScr = user32.NewProc("ClientToScreen")
	pTrackMouse  = user32.NewProc("TrackMouseEvent")
	pSetCursor   = user32.NewProc("SetCursor")
	pGetFocus    = user32.NewProc("GetFocus")
	pSetWindowP  = user32.NewProc("SetWindowPos")
	pIsVisible   = user32.NewProc("IsWindowVisible")
	pPostMessage = user32.NewProc("PostMessageW")
	pDrawText    = user32.NewProc("DrawTextW")
	pGetTick     = kernel32.NewProc("GetTickCount")
	pCreatePen   = gdi.NewProc("CreatePen")
	pCreateBrush = gdi.NewProc("CreateSolidBrush")
	pDeleteObj   = gdi.NewProc("DeleteObject")
	pSelectObj   = gdi.NewProc("SelectObject")
	pRoundRect   = gdi.NewProc("RoundRect")
	pCompatDC    = gdi.NewProc("CreateCompatibleDC")
	pCompatBmp   = gdi.NewProc("CreateCompatibleBitmap")
	pBitBlt      = gdi.NewProc("BitBlt")
	pDeleteDC    = gdi.NewProc("DeleteDC")
	pSetBkMode   = gdi.NewProc("SetBkMode")
	pSetTextCol  = gdi.NewProc("SetTextColor")
	pShellExec   = shell32.NewProc("ShellExecuteW")
	pDwmAttr     = dwmapi.NewProc("DwmSetWindowAttribute")
	pSetTheme    = uxtheme.NewProc("SetWindowTheme")
)

func rgb(r, g, b uint32) uintptr { return uintptr(r | g<<8 | b<<16) }

var (
	colBg      = rgb(0x0F, 0x11, 0x15)
	colPanel   = rgb(0x17, 0x1A, 0x21)
	colBorder  = rgb(0x26, 0x2B, 0x36)
	colField   = rgb(0x10, 0x12, 0x18)
	colText    = rgb(0xE6, 0xE8, 0xEE)
	colMuted   = rgb(0x8B, 0x93, 0xA5)
	colAccent  = rgb(0xFF, 0x6B, 0x1A) // FL orange, from the logo
	colAccentH = rgb(0xFF, 0x85, 0x3D)
	colAccentP = rgb(0xE0, 0x5A, 0x10)
	colPurple  = rgb(0x8B, 0x3D, 0xFF) // the logo's purple
	colPurpleH = rgb(0x9F, 0x5C, 0xFF)
	colBtn     = rgb(0x22, 0x27, 0x33)
	colBtnH    = rgb(0x2C, 0x33, 0x43)
	colBtnP    = rgb(0x1B, 0x1F, 0x29)
	colOff     = rgb(0x3A, 0x41, 0x52)
)

const (
	wmPaint        = 0x000F
	wmEraseBkgnd   = 0x0014
	wmSetCursor    = 0x0020
	wmActivate     = 0x0006
	wmMouseMove    = 0x0200
	wmLButtonDown  = 0x0201
	wmLButtonUp    = 0x0202
	wmMouseLeave   = 0x02A3
	wmCtlColorEdit = 0x0133
	wmAppRefresh   = 0x8001

	dtLeft       = 0x0000
	dtCenter     = 0x0001
	dtRight      = 0x0002
	dtVCenter    = 0x0004
	dtSingleLine = 0x0020
	dtEllipsis   = 0x8000
	dtNoPrefix   = 0x0800

	idMenu  = 120
	idClips = 132
	idMix   = 133

	idTabConvert = 140
	idTabInfo    = 141
	idPage       = 150 // + page number
	idSaveInfo   = 160
	idTakes      = 161
	idBatch      = 164
	idPlay       = 162
	idStop       = 163

	btnSecondary = 0
	btnPrimary   = 1
	btnIcon      = 2
	btnChoice    = 3 // selectable card
	btnTab       = 4
	btnPage      = 5
)

// cfg holds the settings of the window and its menu, kept between starts.
var (
	cfg        = convert.Defaults()
	cfgChanged bool
)

type paintStruct struct {
	hdc      uintptr
	fErase   int32
	rcPaint  rect
	fRestore int32
	fIncUpd  int32
	reserved [32]byte
}

type trackMouse struct {
	size, flags uint32
	hwnd        uintptr
	hover       uint32
}

type btn struct {
	id    int
	rc    rect
	label string
	kind  int
	sub   string
}

var (
	fTitle, fSub, fBtn, fSmall, fRow uintptr
	brBg, brPanel, brField           uintptr
	btns                             []btn
	hover, pressed                   = -1, -1
	tracking                         bool
	hMenu, hMenuBar                  uintptr
	menuHover, menuPressed           = -1, -1
	menuHiddenAt                     uint32
	resultCard, sessionCard, fieldRc rect
	hintRc, subRc, verRc, titleRc    rect
	modeRc, tabLine, playRc          rect
)

func darkTitleBar(hwnd uintptr) {
	v := uint32(1)
	pDwmAttr.Call(hwnd, 20, uintptr(unsafe.Pointer(&v)), 4)
	pDwmAttr.Call(hwnd, 19, uintptr(unsafe.Pointer(&v)), 4)
}

func darkScroll(h uintptr) {
	pSetTheme.Call(h, uintptr(unsafe.Pointer(u16("DarkMode_Explorer"))), 0)
}

func openInExplorer(path string) {
	args := `/select,"` + path + `"`
	pShellExec.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16("explorer.exe"))),
		uintptr(unsafe.Pointer(u16(args))), 0, 1)
}

func childOf(parent uintptr, class, text string, style, exStyle uint32, id int) uintptr {
	r, _, _ := pCreateWindowExW.Call(uintptr(exStyle), uintptr(unsafe.Pointer(u16(class))),
		uintptr(unsafe.Pointer(u16(text))), uintptr(style|wsChild|wsVisible),
		0, 0, 10, 10, parent, uintptr(id), 0, 0)
	return r
}

func createControls(hwnd uintptr) {
	hMain = hwnd
	uiFont = makeFont("Segoe UI", 10, 400)
	monoFont = makeFont("Consolas", 10, 400)
	fTitle = makeFont("Segoe UI", 18, 700)
	fSub = makeFont("Segoe UI", 9, 400)
	fBtn = makeFont("Segoe UI", 10, 600)
	fSmall = makeFont("Segoe UI", 8, 700)
	fRow = makeFont("Segoe UI", 10, 400)
	brBg, _, _ = pCreateBrush.Call(colBg)
	brPanel, _, _ = pCreateBrush.Call(colPanel)
	brField, _, _ = pCreateBrush.Call(colField)

	hEdit = childOf(hwnd, "EDIT", "", wsTabStop|esAutoHScroll, 0, idEdit)
	hResult = childOf(hwnd, "EDIT", "", wsTabStop|wsVScroll|esMultiline|esAutoVScroll|esReadOnly, 0, idResult)
	hookResult()
	setFont(hEdit, uiFont)
	setFont(hResult, monoFont)
	darkScroll(hResult)
	pSendMessageW.Call(hResult, 0x00C5, 0, 0) // EM_LIMITTEXT: lift the 32K default so long tempo maps fit
	setText(hResult, "1. Choose a Pro Tools session (.ptx).\n2. Choose what to convert.\n3. Click Create FL Studio project.\n\nKeep the Audio Files folder next to the .ptx. More options: menu, top right.\nThe Info tab shows everything found in the session, unused takes included.\n\nBased on ptx-to-flp by alengaa (MIT License).")
	pDragAcceptFiles.Call(hwnd, 1)
	createMenu()
}

func layout() {
	if hEdit == 0 || hResult == 0 {
		return
	}
	var rc rect
	pGetClientRect.Call(hMain, uintptr(unsafe.Pointer(&rc)))
	w, h := int(rc.right), int(rc.bottom)
	m := scale(24)
	mv := func(hw uintptr, x, y, cw, ch int) {
		pMoveWindow.Call(hw, uintptr(x), uintptr(y), uintptr(cw), uintptr(ch), 1)
	}
	R := func(x, y, cw, ch int) rect { return rect{int32(x), int32(y), int32(x + cw), int32(y + ch)} }

	titleRc = R(m, scale(12), scale(110), scale(68)) // the logo
	subRc = R(m+scale(122), scale(30), w-2*m-scale(300), scale(30))
	menuBtn := R(w-m-scale(40), scale(20), scale(40), scale(40))
	verRc = R(w-m-scale(40)-scale(130), scale(30), scale(120), scale(20))

	ty := scale(88)
	tabs := []btn{
		{idTabConvert, R(m, ty, scale(110), scale(36)), "Convert", btnTab, ""},
		{idTabInfo, R(m+scale(110), ty, scale(90), scale(36)), "Info", btnTab, ""},
	}
	tabLine = R(m, ty+scale(36), w-2*m, 1)
	y := scale(140)
	cardH := scale(150)
	sessionCard = R(m, y, w-2*m, cardH)
	fieldRc = R(m+scale(16), y+scale(38), w-2*m-scale(32), scale(40))
	// the single-line edit sits vertically centred in its field
	eh := scale(22)
	mv(hEdit, m+scale(30), y+scale(38)+(scale(40)-eh)/2, w-2*m-scale(60), eh)
	by := y + scale(92)
	b1 := R(m+scale(16), by, scale(160), scale(38))
	b2 := R(m+scale(16)+scale(160)+scale(10), by, scale(200), scale(38))
	b3 := R(int(b2.right)+scale(10), by, scale(210), scale(38))
	hintRc = R(int(b3.right)+scale(14), by, w-m-scale(16)-int(b3.right)-scale(14), scale(38))
	y += cardH + scale(16)
	var extra []btn
	if !showInfo {
		modeRc = R(m+scale(2), y-scale(2), w-2*m, scale(20))
		y += scale(24)
		cw, ch := (w-2*m-scale(12))/2, scale(92)
		c1 := R(m, y, cw, ch)
		c2 := R(m+cw+scale(12), y, w-2*m-cw-scale(12), ch)
		y += ch + scale(16)
		extra = []btn{
			{idClips, c1, "Tracks only", btnChoice, "Clips in the right place with their clip gain, one mixer track each. No effects, no fader levels."},
			{idMix, c2, "Tracks + effects", btnChoice, "Pro Tools volumes and automation, buses and sends, FL effects for the plug-ins."},
			{idFlp, R(m, y, w-2*m, scale(50)), "Create FL Studio project", btnPrimary, ""},
		}
		y += scale(50) + scale(16)
	} else {
		x := m
		for i, p := range infoPages {
			pw := scale(24) + scale(8)*len(p)
			extra = append(extra, btn{idPage + i, R(x, y, pw, scale(34)), p, btnPage, ""})
			x += pw + scale(8)
		}
		extra = append(extra, btn{idSaveInfo, R(w-m-scale(120), y, scale(120), scale(34)), "Save report", btnSecondary, ""})
		y += scale(34) + scale(12)
	}
	rh := h - y - m
	if rh < scale(80) {
		rh = scale(80)
	}
	if showInfo && infoPage == pageTakes {
		bh := scale(44)
		extra = append(extra, btn{idTakes, R(m, h-m-bh, w-2*m, bh), "Create FL Studio project with the unused takes (muted)", btnPrimary, ""})
		ph := scale(34)
		py := h - m - bh - scale(12) - ph
		playRc = R(m+scale(4), py, w-2*m-scale(4), ph)
		rh -= bh + ph + scale(24)
	}
	resultCard = R(m, y, w-2*m, rh)
	mv(hResult, m+scale(14), y+scale(12), w-2*m-scale(28), rh-scale(24))

	btns = append(tabs,
		btn{idBrowse, b1, "Choose a .ptx file", btnSecondary, ""},
		btn{idFolder, b2, "Choose project folder", btnSecondary, ""},
		btn{idBatch, b3, "Convert a whole folder", btnSecondary, ""})
	btns = append(btns, extra...)
	btns = append(btns, btn{idMenu, menuBtn, "", btnIcon, ""}) // last: toggleMenu looks for it there
	pInvalidate.Call(hMain, 0, 1)
}

// ---------------------------------------------------------------- drawing helpers

func fillRc(dc uintptr, rc rect, col uintptr) {
	br, _, _ := pCreateBrush.Call(col)
	pFillRect.Call(dc, uintptr(unsafe.Pointer(&rc)), br)
	pDeleteObj.Call(br)
}

func rrect(dc uintptr, rc rect, radius int, fill, border uintptr) {
	br, _, _ := pCreateBrush.Call(fill)
	pen, _, _ := pCreatePen.Call(0, 1, border)
	ob, _, _ := pSelectObj.Call(dc, br)
	op, _, _ := pSelectObj.Call(dc, pen)
	r := scale(radius)
	pRoundRect.Call(dc, uintptr(rc.left), uintptr(rc.top), uintptr(rc.right), uintptr(rc.bottom), uintptr(r), uintptr(r))
	pSelectObj.Call(dc, ob)
	pSelectObj.Call(dc, op)
	pDeleteObj.Call(br)
	pDeleteObj.Call(pen)
}

func drawText(dc uintptr, s string, rc rect, flags uint32, font, col uintptr) {
	of, _, _ := pSelectObj.Call(dc, font)
	pSetTextCol.Call(dc, col)
	pSetBkMode.Call(dc, 1) // transparent
	p := u16(s)
	pDrawText.Call(dc, uintptr(unsafe.Pointer(p)), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), uintptr(flags|dtNoPrefix))
	pSelectObj.Call(dc, of)
}

func drawButton(dc uintptr, b btn, hov, press bool) {
	switch b.kind {
	case btnIcon:
		fill, border := colPanel, colBorder
		if press {
			fill = colBtnP
		} else if hov {
			fill = colBtnH
		}
		rrect(dc, b.rc, 12, fill, border)
		cx := int(b.rc.left+b.rc.right) / 2
		cy := int(b.rc.top+b.rc.bottom) / 2
		lw, lh, gap := scale(18), scale(2), scale(5)
		for i := -1; i <= 1; i++ {
			y := cy + i*(lh+gap) - lh/2
			fillRc(dc, rect{int32(cx - lw/2), int32(y), int32(cx + lw/2), int32(y + lh)}, colText)
		}
	case btnTab, btnPage:
		on := b.id == idTabInfo && showInfo || b.id == idTabConvert && !showInfo || b.id == idPage+infoPage
		col := colMuted
		if on || hov {
			col = colText
		}
		if b.kind == btnPage {
			fill, border := colPanel, colBorder
			if on {
				fill, border = colBtnH, colPurple
			}
			rrect(dc, b.rc, 10, fill, border)
		} else if on {
			gradient(dc, rect{b.rc.left, b.rc.bottom - int32(scale(2)), b.rc.right, b.rc.bottom + 1}, colAccent, colPurple, 0)
		}
		drawText(dc, b.label, b.rc, dtCenter|dtVCenter|dtSingleLine, fBtn, col)
	case btnChoice:
		on := cfg.Mixer == (b.id == idMix)
		fill, border := colPanel, colBorder
		if hov || press {
			fill = colBtnP
		}
		if on {
			border = colAccent
		}
		rrect(dc, b.rc, 14, fill, border)
		if on { // second outline: the choice must be obvious at a glance
			in := rect{b.rc.left + 1, b.rc.top + 1, b.rc.right - 1, b.rc.bottom - 1}
			rrect(dc, in, 14, fill, border)
		}
		d := scale(18)
		x, y := int(b.rc.left)+scale(16), int(b.rc.top)+scale(15)
		ring := colOff
		if on {
			ring = colAccent
		}
		rrect(dc, rect{int32(x), int32(y), int32(x + d), int32(y + d)}, 18, colField, ring)
		if on {
			k := scale(5)
			rrect(dc, rect{int32(x + k), int32(y + k), int32(x + d - k), int32(y + d - k)}, 18, colAccent, colAccent)
		}
		t := rect{int32(x + d + scale(10)), int32(y - scale(3)), b.rc.right - int32(scale(12)), int32(y + d + scale(3))}
		drawText(dc, b.label, t, dtLeft|dtVCenter|dtSingleLine, fBtn, colText)
		u := rect{t.left, t.bottom + int32(scale(3)), t.right, b.rc.bottom - int32(scale(6))}
		drawText(dc, b.sub, u, dtLeft|0x0010, fSub, colMuted) // word wrap
	default:
		fill, border, txt := colBtn, colBorder, colText
		if b.kind == btnPrimary {
			white := rgb(0xFF, 0xFF, 0xFF)
			if busy {
				rrect(dc, b.rc, 10, colBtn, colBorder)
				p := b.rc
				p.right = p.left + int32(int(p.right-p.left)*progress/1000)
				gradient(dc, p, colAccent, mix(colAccent, colPurple, float64(progress)/1000), 10)
				drawText(dc, fmt.Sprintf("%s...  %d%%", busyLabel, progress/10), b.rc, dtCenter|dtVCenter|dtSingleLine, fBtn, white)
				return
			}
			c1, c2 := colAccent, colPurple
			if press {
				c1, c2 = colAccentP, mix(colPurple, 0, 0.15)
			} else if hov {
				c1, c2 = colAccentH, colPurpleH
			}
			gradient(dc, b.rc, c1, c2, 10)
			drawText(dc, b.label, b.rc, dtCenter|dtVCenter|dtSingleLine, fBtn, white)
			return
		} else if press {
			fill = colBtnP
		} else if hov {
			fill = colBtnH
		}
		rrect(dc, b.rc, 10, fill, border)
		drawText(dc, b.label, b.rc, dtCenter|dtVCenter|dtSingleLine, fBtn, txt)
	}
}

// paintBuffered draws into an off-screen bitmap and copies it, so nothing flickers.
func paintBuffered(hwnd uintptr, draw func(dc uintptr, w, h int)) {
	var ps paintStruct
	dc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var rc rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := int(rc.right), int(rc.bottom)
	mem, _, _ := pCompatDC.Call(dc)
	bmp, _, _ := pCompatBmp.Call(dc, uintptr(w), uintptr(h))
	old, _, _ := pSelectObj.Call(mem, bmp)
	draw(mem, w, h)
	pBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), mem, 0, 0, 0x00CC0020) // SRCCOPY
	pSelectObj.Call(mem, old)
	pDeleteObj.Call(bmp)
	pDeleteDC.Call(mem)
	pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
}

func paintMain(dc uintptr, w, h int) {
	fillRc(dc, rect{0, 0, int32(w), int32(h)}, colBg)
	if lw := drawLogo(dc, int(titleRc.left), int(titleRc.top), int(titleRc.bottom-titleRc.top)); lw > 0 {
		subRc.left = titleRc.left + int32(lw+scale(14))
	} else {
		drawText(dc, "FLPTX", titleRc, dtLeft|dtVCenter|dtSingleLine, fTitle, colText)
	}
	drawText(dc, "Pro Tools sessions to FL Studio", subRc, dtLeft|dtVCenter|dtSingleLine, fSub, colMuted)
	drawText(dc, "v"+version, verRc, dtRight|dtVCenter|dtSingleLine, fSub, colMuted)

	rrect(dc, sessionCard, 16, colPanel, colBorder)
	lab := sessionCard
	lab.left += int32(scale(18))
	lab.top += int32(scale(12))
	lab.bottom = lab.top + int32(scale(18))
	drawText(dc, "SESSION", lab, dtLeft|dtVCenter|dtSingleLine, fSmall, colMuted)
	rrect(dc, fieldRc, 10, colField, colBorder)
	drawText(dc, "or drop a .ptx or .zip here", hintRc, dtLeft|dtVCenter|dtSingleLine|dtEllipsis, fSub, colMuted)

	fillRc(dc, tabLine, colBorder)
	if !showInfo {
		drawText(dc, "WHAT DO YOU WANT TO CONVERT?", modeRc, dtLeft|dtVCenter|dtSingleLine, fSmall, colMuted)
	}
	if showInfo && infoPage == pageTakes {
		s := playNote
		if s == "" {
			s = "Double-click a file to open it in your player"
		}
		drawText(dc, s, playRc, dtLeft|dtVCenter|dtSingleLine|dtEllipsis, fSub, colMuted)
	}
	rrect(dc, resultCard, 16, colPanel, colBorder)
	for i, b := range btns {
		drawButton(dc, b, i == hover, i == pressed)
	}
}

func hitBtn(lparam uintptr) int {
	x, y := int32(int16(lparam&0xffff)), int32(int16((lparam>>16)&0xffff))
	for i, b := range btns {
		if x >= b.rc.left && x < b.rc.right && y >= b.rc.top && y < b.rc.bottom {
			return i
		}
	}
	return -1
}

func runBtn(id int) {
	if id >= idPage && id < idPage+len(infoPages) {
		infoPage = id - idPage
		showInfoPage()
		return
	}
	switch id {
	case idTabConvert, idTabInfo:
		if showInfo != (id == idTabInfo) {
			showInfo = !showInfo
			switchTab()
		}
	case idSaveInfo:
		saveInfo()
	case idTakes:
		createWithTakes()
	case idBrowse:
		browse()
	case idFolder:
		browseFolder()
	case idFlp:
		createFLP()
	case idBatch:
		convertFolder()
	case idClips, idMix:
		cfg.Mixer = id == idMix
		saveSettings()
		pInvalidate.Call(hMain, 0, 0)
	case idMenu:
		toggleMenu()
	}
}

// themeMainProc handles the painting, mouse and colour messages of the main window.
func themeMainProc(hwnd, msg, wparam, lparam uintptr) (uintptr, bool) {
	switch uint32(msg) {
	case wmEraseBkgnd:
		return 1, true
	case wmPaint:
		paintBuffered(hwnd, paintMain)
		return 0, true
	case wmMouseMove:
		if !tracking {
			tm := trackMouse{flags: 2, hwnd: hwnd}
			tm.size = uint32(unsafe.Sizeof(tm))
			pTrackMouse.Call(uintptr(unsafe.Pointer(&tm)))
			tracking = true
		}
		if i := hitBtn(lparam); i != hover {
			hover = i
			pInvalidate.Call(hwnd, 0, 0)
		}
		return 0, true
	case wmMouseLeave:
		tracking = false
		if hover != -1 {
			hover = -1
			pInvalidate.Call(hwnd, 0, 0)
		}
		return 0, true
	case wmSetCursor:
		if hover >= 0 {
			c, _, _ := pLoadCursorW.Call(0, 32649) // IDC_HAND
			pSetCursor.Call(c)
			return 1, true
		}
	case wmLButtonDown:
		if i := hitBtn(lparam); i >= 0 {
			pressed = i
			pSetCapture.Call(hwnd)
			pInvalidate.Call(hwnd, 0, 0)
		}
		return 0, true
	case wmLButtonUp:
		if pressed >= 0 {
			p := pressed
			pressed = -1
			pRelCapture.Call()
			pInvalidate.Call(hwnd, 0, 0)
			if hitBtn(lparam) == p {
				runBtn(btns[p].id)
			}
		}
		return 0, true
	case wmAppRefresh:
		if strings.TrimSpace(getText(hEdit)) != "" {
			extract()
		}
		return 0, true
	case wmCtlColorEdit, wmCtlColorStatic:
		return editColors(wparam, lparam), true
	}
	return 0, false
}

// editColors paints the two text boxes (and the menu's number boxes) dark.
func editColors(dc, ctl uintptr) uintptr {
	pSetTextCol.Call(dc, colText)
	pSetBkMode.Call(dc, 2) // opaque, so the text background matches
	bg, br := colField, brField
	if ctl == hResult {
		bg, br = colPanel, brPanel
	}
	if (ctl == hLines && cfg.AllTracks) || ctl == 0 {
		pSetTextCol.Call(dc, colMuted)
	}
	pSetBkCol(dc, bg)
	return br
}

func pSetBkCol(dc, col uintptr) { pSetBkColor.Call(dc, col) }

// ---------------------------------------------------------------- hamburger menu

type menuRow struct {
	label string
	flag  *bool    // switch rows
	edit  *uintptr // number rows
}

var menuRows []menuRow

const menuClass = "PTXToFLPMenu"

func createMenu() {
	inst, _, _ := pGetModuleHandleW.Call(0)
	cur, _, _ := pLoadCursorW.Call(0, idcArrow)
	wc := wndClassEx{lpfnWndProc: syscall.NewCallback(menuProc), hInstance: inst, hCursor: cur, lpszClassName: u16(menuClass)}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	// WS_POPUP | WS_BORDER-less, tool window so it has no taskbar button
	hMenu, _, _ = pCreateWindowExW.Call(0x00000080, uintptr(unsafe.Pointer(u16(menuClass))), 0,
		0x80000000, 0, 0, uintptr(scale(360)), uintptr(scale(46+14*46+12)), hMain, 0, inst, 0)
	hBar = childOf(hMenu, "EDIT", strconv.Itoa(max(cfg.StartBar, 1)), wsTabStop|esAutoHScroll|esNumber, 0, idBar)
	hDelay = childOf(hMenu, "EDIT", strconv.Itoa(cfg.VoiceDelayMS), wsTabStop|esAutoHScroll|esNumber, 0, idDelay)
	hLines = childOf(hMenu, "EDIT", strconv.Itoa(cfg.Lines), wsTabStop|esAutoHScroll|esNumber, 0, idLines)
	setFont(hBar, uiFont)
	setFont(hLines, uiFont)
	setFont(hDelay, uiFont)
	menuRows = []menuRow{
		{label: "Song starts at bar", edit: &hBar},
		{label: "Tracks to copy (0 = none)", edit: &hLines},
		{label: "Delay voices by (ms)", edit: &hDelay},
		{label: "Copy all tracks", flag: &cfg.AllTracks},
		{label: "Include old takes", flag: &cfg.OldTakes},
		{label: "Fix the tempo if needed", flag: &cfg.FixTempo},
		{label: "Include takes placed nowhere", flag: &cfg.Recover},
		{label: "Include fade pieces", flag: &cfg.Fades},
		{label: "Add WAVs the .ptx does not know", flag: &cfg.Disk},
		{label: "FL Studio 20 format (no fades)", flag: &cfg.FL20},
		{label: "Colour and group tracks", flag: &cfg.Colors},
		{label: "Copy the audio into the project folder", flag: &cfg.Collect},
		{label: "Open in FL Studio when done", flag: &cfg.OpenFL},
		{label: "Open folder when done", flag: &cfg.OpenFolder},
	}
	layoutMenu()
}

func menuRowRect(i, w int) rect {
	top := scale(46) + i*scale(46)
	return rect{0, int32(top), int32(w), int32(top + scale(46))}
}

func layoutMenu() {
	var rc rect
	pGetClientRect.Call(hMenu, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.right)
	for i, r := range menuRows {
		if r.edit == nil {
			continue
		}
		rr := menuRowRect(i, w)
		ew, eh := scale(60), scale(22)
		x := w - scale(16) - scale(8) - ew
		pMoveWindow.Call(*r.edit, uintptr(x), uintptr(int(rr.top)+(scale(46)-eh)/2), uintptr(ew), uintptr(eh), 1)
	}
}

func toggleMenu() {
	if v, _, _ := pIsVisible.Call(hMenu); v != 0 {
		pShowWindow.Call(hMenu, 0)
		return
	}
	// the click that closed the menu by taking focus must not reopen it straight away
	if t, _, _ := pGetTick.Call(); uint32(t)-menuHiddenAt < 250 {
		return
	}
	b := btns[len(btns)-1].rc
	pt := point{b.right, b.bottom + int32(scale(8))}
	pClientToScr.Call(hMain, uintptr(unsafe.Pointer(&pt)))
	var mr rect
	pGetClientRect.Call(hMenu, uintptr(unsafe.Pointer(&mr)))
	x := int(pt.x) - int(mr.right)
	cfgChanged = false
	pSetWindowP.Call(hMenu, 0, uintptr(x), uintptr(pt.y), 0, 0, 0x0001|0x0004|0x0040) // NOSIZE|NOZORDER|SHOWWINDOW
	pSetFocus.Call(hMenu)
}

func paintMenu(dc uintptr, w, h int) {
	fillRc(dc, rect{0, 0, int32(w), int32(h)}, colPanel)
	rrect(dc, rect{0, 0, int32(w), int32(h)}, 0, colPanel, colBorder)
	head := rect{int32(scale(18)), 0, int32(w), int32(scale(46))}
	drawText(dc, "OPTIONS", head, dtLeft|dtVCenter|dtSingleLine, fSmall, colMuted)
	for i, r := range menuRows {
		rr := menuRowRect(i, w)
		if i == menuHover && r.flag != nil {
			fillRc(dc, rr, colBtnH)
		}
		lab := rr
		lab.left += int32(scale(18))
		lab.right -= int32(scale(80))
		drawText(dc, r.label, lab, dtLeft|dtVCenter|dtSingleLine|dtEllipsis, fRow, colText)
		if r.flag != nil {
			sw, sh := scale(40), scale(22)
			x := int(rr.right) - scale(16) - sw
			y := int(rr.top) + (scale(46)-sh)/2
			sr := rect{int32(x), int32(y), int32(x + sw), int32(y + sh)}
			col := colOff
			if *r.flag {
				col = colPurple
			}
			rrect(dc, sr, 22, col, col)
			kd := sh - scale(6)
			kx := x + scale(3)
			if *r.flag {
				kx = x + sw - scale(3) - kd
			}
			rrect(dc, rect{int32(kx), int32(y + scale(3)), int32(kx + kd), int32(y + scale(3) + kd)}, 22, rgb(0xFF, 0xFF, 0xFF), rgb(0xFF, 0xFF, 0xFF))
		} else if r.edit != nil {
			ew, eh := scale(60), scale(22)
			x := w - scale(16) - scale(8) - ew
			y := int(rr.top) + (scale(46)-eh)/2
			rrect(dc, rect{int32(x - scale(6)), int32(y - scale(3)), int32(x + ew + scale(6)), int32(y + eh + scale(3))}, 8, colField, colBorder)
		}
	}
}

func menuRowAt(lparam uintptr, w int) int {
	y := int32(int16((lparam >> 16) & 0xffff))
	for i := range menuRows {
		rr := menuRowRect(i, w)
		if y >= rr.top && y < rr.bottom {
			return i
		}
	}
	return -1
}

func updateLinesEnabled() {
	on := uintptr(1)
	if cfg.AllTracks {
		on = 0
	}
	pEnableWindow.Call(hLines, on)
}

func menuProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	var rc rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.right)
	switch uint32(msg) {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		paintBuffered(hwnd, paintMenu)
		return 0
	case wmActivate:
		if wparam&0xffff == 0 { // lost focus: close, and refresh the summary if an option changed
			pShowWindow.Call(hwnd, 0)
			t, _, _ := pGetTick.Call()
			menuHiddenAt = uint32(t)
			saveSettings()
			if cfgChanged {
				cfgChanged = false
				pPostMessage.Call(hMain, wmAppRefresh, 0, 0)
			}
		}
		return 0
	case wmMouseMove:
		if i := menuRowAt(lparam, w); i != menuHover {
			menuHover = i
			pInvalidate.Call(hwnd, 0, 0)
		}
		return 0
	case wmLButtonUp:
		if i := menuRowAt(lparam, w); i >= 0 && menuRows[i].flag != nil {
			*menuRows[i].flag = !*menuRows[i].flag
			cfgChanged = true
			updateLinesEnabled()
			pInvalidate.Call(hwnd, 0, 0)
		}
		return 0
	case wmCtlColorEdit, wmCtlColorStatic:
		return editColors(wparam, lparam)
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}
