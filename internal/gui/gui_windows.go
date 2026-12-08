//go:build windows

package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/FamtyTG/DiscordPhoenix/internal/patcher"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	uxtheme  = syscall.NewLazyDLL("uxtheme.dll")

	pRegisterClassExW        = user32.NewProc("RegisterClassExW")
	pCreateWindowExW         = user32.NewProc("CreateWindowExW")
	pDefWindowProcW          = user32.NewProc("DefWindowProcW")
	pGetMessageW             = user32.NewProc("GetMessageW")
	pTranslateMessage        = user32.NewProc("TranslateMessage")
	pDispatchMessageW        = user32.NewProc("DispatchMessageW")
	pPostQuitMessage         = user32.NewProc("PostQuitMessage")
	pShowWindow              = user32.NewProc("ShowWindow")
	pUpdateWindow            = user32.NewProc("UpdateWindow")
	pSendMessageW            = user32.NewProc("SendMessageW")
	pPostMessageW            = user32.NewProc("PostMessageW")
	pSetWindowTextW          = user32.NewProc("SetWindowTextW")
	pGetWindowTextW          = user32.NewProc("GetWindowTextW")
	pGetWindowTextLengthW    = user32.NewProc("GetWindowTextLengthW")
	pEnableWindow            = user32.NewProc("EnableWindow")
	pLoadCursorW             = user32.NewProc("LoadCursorW")
	pGetSystemMetrics        = user32.NewProc("GetSystemMetrics")
	pInvalidateRect          = user32.NewProc("InvalidateRect")
	pGetClientRect           = user32.NewProc("GetClientRect")
	pFillRect                = user32.NewProc("FillRect")
	pDrawTextW               = user32.NewProc("DrawTextW")
	pMessageBoxW             = user32.NewProc("MessageBoxW")
	pSetProcessDPIAware      = user32.NewProc("SetProcessDPIAware")
	pGetDpiForWindow         = user32.NewProc("GetDpiForWindow")
	pBeginPaint              = user32.NewProc("BeginPaint")
	pEndPaint                = user32.NewProc("EndPaint")
	pCreateSolidBrush        = gdi32.NewProc("CreateSolidBrush")
	pDeleteObject            = gdi32.NewProc("DeleteObject")
	pCreateFontW             = gdi32.NewProc("CreateFontW")
	pSetTextColor            = gdi32.NewProc("SetTextColor")
	pSetBkColor              = gdi32.NewProc("SetBkColor")
	pSetBkMode               = gdi32.NewProc("SetBkMode")
	pSelectObject            = gdi32.NewProc("SelectObject")
	pCreateRoundRectRgn      = gdi32.NewProc("CreateRoundRectRgn")
	pFillRgn                 = gdi32.NewProc("FillRgn")
	pGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	pDwmSetWindowAttribute   = dwmapi.NewProc("DwmSetWindowAttribute")
	pSHBrowseForFolderW      = shell32.NewProc("SHBrowseForFolderW")
	pSHGetPathFromIDListW    = shell32.NewProc("SHGetPathFromIDListW")
	pCoTaskMemFree           = ole32.NewProc("CoTaskMemFree")
	pCoInitializeEx          = ole32.NewProc("CoInitializeEx")
	pSetWindowTheme          = uxtheme.NewProc("SetWindowTheme")
)

const (
	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsVisible     = 0x10000000
	wsChild       = 0x40000000
	wsTabStop     = 0x00010000
	wsVScroll     = 0x00200000
	wsBorder      = 0x00800000

	bsAutoCheckBox = 0x0003
	bsOwnerDraw    = 0x000B
	bmGetCheck     = 0x00F0
	bmSetCheck     = 0x00F1
	bstChecked     = 1

	esAutoHScroll = 0x0080
	esMultiline   = 0x0004
	esReadOnly    = 0x0800
	esAutoVScroll = 0x0040
	emSetSel      = 0x00B1
	emReplaceSel  = 0x00C2

	wmDestroy        = 0x0002
	wmPaint          = 0x000F
	wmSetFont        = 0x0030
	wmCommand        = 0x0111
	wmCtlColorEdit   = 0x0133
	wmCtlColorStatic = 0x0138
	wmCtlColorBtn    = 0x0135
	wmDrawItem       = 0x002B
	wmAppUpdateUI    = 0x8001

	idcArrow  = 32512
	swShow    = 5
	smCxScreen = 0
	smCyScreen = 1

	dtCenter     = 0x0001
	dtVCenter    = 0x0004
	dtSingleLine = 0x0020

	odsSelected = 0x0001
	odsDisabled = 0x0004

	transparentBk = 1

	// Control IDs
	idPathEdit     = 101
	idBrowseBtn    = 102
	idChkExp       = 103
	idChkRemoveOld = 104
	idChkShortcuts = 105
	idChkStartup   = 106
	idChkLaunch    = 107
	idInstallBtn   = 108
	idOpenDirBtn   = 109
	idLogEdit      = 110
)

// Colors in Win32 COLORREF (0x00BBGGRR)
const (
	colBg           = 0x00221F1E // #1E1F22
	colSurface      = 0x00312D2B // #2B2D31
	colSurfaceHover = 0x00403A38 // #383A40
	colBlurple      = 0x00F26558 // #5865F2
	colBlurpleDown  = 0x00C45247 // #4752C4
	colBlurpleDis   = 0x0070423C // #3C4270
	colGreen        = 0x005AA523 // #23A55A
	colText         = 0x00F5F3F2 // #F2F3F5
	colMuted        = 0x00C1BAB5 // #B5BAC1
	colTrack        = 0x00383533 // #333538
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type rect struct {
	left, top, right, bottom int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

type paintStruct struct {
	hdc        uintptr
	fErase     int32
	rcPaint    rect
	fRestore   int32
	fIncUpdate int32
	rgbRes     [32]byte
}

type drawItemStruct struct {
	ctlType    uint32
	ctlID      uint32
	itemID     uint32
	itemAction uint32
	itemState  uint32
	hwndItem   uintptr
	hdc        uintptr
	rcItem     rect
	itemData   uintptr
}

type browseInfoW struct {
	hwndOwner      uintptr
	pidlRoot       uintptr
	pszDisplayName *uint16
	lpszTitle      *uint16
	ulFlags        uint32
	lpfn           uintptr
	lParam         uintptr
	iImage         int32
}

type appState struct {
	mu           sync.Mutex
	hwnd         uintptr
	hSubtitle    uintptr
	hPathEdit    uintptr
	hBrowseBtn   uintptr
	hChkExp      uintptr
	hChkRemove   uintptr
	hChkShortcut uintptr
	hChkStartup  uintptr
	hChkLaunch   uintptr
	hStatusLbl   uintptr
	hLogEdit     uintptr
	hInstallBtn  uintptr
	hOpenDirBtn  uintptr

	brushBg      uintptr
	brushSurface uintptr
	fontTitle    uintptr
	fontNormal   uintptr
	fontBold     uintptr
	fontMono     uintptr

	dpiScale float64
	progress int
	progRect rect

	installing  bool
	installed   bool
	installedEx string
	installedDr string

	pendingStatus   string
	hasStatusUpdate bool
	pendingSubtitle string
	hasSubtitle     bool
	pendingLogs     []string
	pendingProg     int
	hasProg         bool
	pendingDone     bool
	pendingErr      error
}

var globalApp *appState

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func (a *appState) s(px int) int32 {
	return int32(float64(px) * a.dpiScale)
}

func createFont(height int32, weight int32, face string) uintptr {
	h, _, _ := pCreateFontW.Call(
		uintptr(uint32(-height)), 0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0, 5, // CLEARTYPE_QUALITY
		0,
		uintptr(unsafe.Pointer(utf16Ptr(face))),
	)
	return h
}

func setFont(hwnd, font uintptr) {
	pSendMessageW.Call(hwnd, wmSetFont, font, 1)
}

func getWindowText(hwnd uintptr) string {
	length, _, _ := pGetWindowTextLengthW.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	pGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), length+1)
	return syscall.UTF16ToString(buf)
}

func isChecked(hwnd uintptr) bool {
	r, _, _ := pSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
	return r == bstChecked
}

func appendLog(hwnd uintptr, text string) {
	length, _, _ := pGetWindowTextLengthW.Call(hwnd)
	pSendMessageW.Call(hwnd, emSetSel, length, length)
	pSendMessageW.Call(hwnd, emReplaceSel, 0, uintptr(unsafe.Pointer(utf16Ptr(text))))
}

func (a *appState) queueUI(fn func()) {
	a.mu.Lock()
	fn()
	hwnd := a.hwnd
	a.mu.Unlock()
	if hwnd != 0 {
		pPostMessageW.Call(hwnd, wmAppUpdateUI, 0, 0)
	}
}

func (a *appState) flushUI() {
	a.mu.Lock()
	status := a.pendingStatus
	hasStatus := a.hasStatusUpdate
	a.hasStatusUpdate = false

	subtitle := a.pendingSubtitle
	hasSub := a.hasSubtitle
	a.hasSubtitle = false

	logs := a.pendingLogs
	a.pendingLogs = nil

	prog := a.pendingProg
	hasProg := a.hasProg
	a.hasProg = false

	done := a.pendingDone
	doneErr := a.pendingErr
	a.pendingDone = false
	a.pendingErr = nil
	a.mu.Unlock()

	if hasSub {
		pSetWindowTextW.Call(a.hSubtitle, uintptr(unsafe.Pointer(utf16Ptr(subtitle))))
	}
	if hasStatus {
		pSetWindowTextW.Call(a.hStatusLbl, uintptr(unsafe.Pointer(utf16Ptr(status))))
	}
	if len(logs) > 0 {
		appendLog(a.hLogEdit, strings.Join(logs, "\r\n")+"\r\n")
	}
	if hasProg {
		a.progress = prog
		pInvalidateRect.Call(a.hwnd, uintptr(unsafe.Pointer(&a.progRect)), 0)
	}
	if done {
		a.installing = false
		a.setControlsEnabled(true)
		if doneErr != nil {
			pSetWindowTextW.Call(a.hStatusLbl, uintptr(unsafe.Pointer(utf16Ptr("Ошибка установки — подробности в журнале"))))
			appendLog(a.hLogEdit, fmt.Sprintf("[ОШИБКА] %v\r\n", doneErr))
			pMessageBoxW.Call(
				a.hwnd,
				uintptr(unsafe.Pointer(utf16Ptr(fmt.Sprintf("Не удалось установить Discord Phoenix:\n\n%v", doneErr)))),
				uintptr(unsafe.Pointer(utf16Ptr("Discord Phoenix Installer"))),
				0x00000010, // MB_ICONERROR
			)
		} else {
			a.installed = true
			pSetWindowTextW.Call(a.hInstallBtn, uintptr(unsafe.Pointer(utf16Ptr("Запустить Discord Phoenix"))))
			pInvalidateRect.Call(a.hInstallBtn, 0, 1)
		}
	}
}

func (a *appState) setControlsEnabled(enabled bool) {
	v := uintptr(0)
	if enabled {
		v = 1
	}
	for _, h := range []uintptr{a.hPathEdit, a.hBrowseBtn, a.hChkExp, a.hChkRemove, a.hChkShortcut, a.hChkStartup, a.hChkLaunch, a.hInstallBtn} {
		pEnableWindow.Call(h, v)
	}
	pInvalidateRect.Call(a.hInstallBtn, 0, 1)
	pInvalidateRect.Call(a.hBrowseBtn, 0, 1)
}

func (a *appState) startInstall() {
	if a.installing {
		return
	}
	if a.installed && a.installedEx != "" {
		if err := patcher.LaunchExecutable(a.installedEx); err != nil {
			pMessageBoxW.Call(
				a.hwnd,
				uintptr(unsafe.Pointer(utf16Ptr(fmt.Sprintf("Не удалось запустить %s:\n%v", a.installedEx, err)))),
				uintptr(unsafe.Pointer(utf16Ptr("Ошибка запуска"))),
				0x00000010,
			)
		}
		return
	}

	opts := patcher.InstallOptions{
		InstallDir:        strings.TrimSpace(getWindowText(a.hPathEdit)),
		EnableExperiments: isChecked(a.hChkExp),
		RemoveOldDiscord:  isChecked(a.hChkRemove),
		CreateShortcuts:   isChecked(a.hChkShortcut),
		AddToStartup:      isChecked(a.hChkStartup),
		LaunchAfter:       isChecked(a.hChkLaunch),
		OnStatus: func(s string) {
			a.queueUI(func() {
				a.pendingStatus = s
				a.hasStatusUpdate = true
			})
		},
		OnProgress: func(pct int) {
			a.queueUI(func() {
				a.pendingProg = pct
				a.hasProg = true
			})
		},
		OnLog: func(line string) {
			a.queueUI(func() {
				a.pendingLogs = append(a.pendingLogs, line)
			})
		},
	}

	a.installing = true
	a.progress = 0
	pInvalidateRect.Call(a.hwnd, uintptr(unsafe.Pointer(&a.progRect)), 0)
	a.setControlsEnabled(false)
	pSetWindowTextW.Call(a.hLogEdit, uintptr(unsafe.Pointer(utf16Ptr(""))))

	go func() {
		res, err := patcher.Install(context.Background(), opts)
		a.queueUI(func() {
			if err == nil && res != nil {
				a.installedEx = res.ExecutablePath
				a.installedDr = res.InstallDir
			}
			a.pendingDone = true
			a.pendingErr = err
		})
	}()
}

func (a *appState) browseFolder() {
	bi := browseInfoW{
		hwndOwner: a.hwnd,
		lpszTitle: utf16Ptr("Выберите папку для установки Discord Phoenix"),
		ulFlags:   0x00000041, // BIF_RETURNONLYFSDIRS | BIF_NEWDIALOGSTYLE
	}
	pidl, _, _ := pSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return
	}
	defer pCoTaskMemFree.Call(pidl)
	buf := make([]uint16, 260)
	ok, _, _ := pSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&buf[0])))
	if ok != 0 {
		chosen := syscall.UTF16ToString(buf)
		if chosen != "" {
			if !strings.EqualFold(filepath.Base(chosen), "DiscordPhoenix") {
				chosen = filepath.Join(chosen, "DiscordPhoenix")
			}
			pSetWindowTextW.Call(a.hPathEdit, uintptr(unsafe.Pointer(utf16Ptr(chosen))))
		}
	}
}

func (a *appState) drawOwnerButton(dis *drawItemStruct) {
	isPrimary := dis.ctlID == idInstallBtn
	disabled := (dis.itemState & odsDisabled) != 0
	pressed := (dis.itemState & odsSelected) != 0

	var bgColor uint32
	if isPrimary {
		switch {
		case disabled:
			bgColor = colBlurpleDis
		case a.installed:
			bgColor = colGreen
		case pressed:
			bgColor = colBlurpleDown
		default:
			bgColor = colBlurple
		}
	} else {
		switch {
		case disabled:
			bgColor = colSurface
		case pressed:
			bgColor = colSurfaceHover
		default:
			bgColor = colSurface
		}
	}

	pFillRect.Call(dis.hdc, uintptr(unsafe.Pointer(&dis.rcItem)), a.brushBg)
	rgn, _, _ := pCreateRoundRectRgn.Call(
		uintptr(dis.rcItem.left),
		uintptr(dis.rcItem.top),
		uintptr(dis.rcItem.right),
		uintptr(dis.rcItem.bottom),
		uintptr(a.s(10)),
		uintptr(a.s(10)),
	)
	br, _, _ := pCreateSolidBrush.Call(uintptr(bgColor))
	pFillRgn.Call(dis.hdc, rgn, br)
	pDeleteObject.Call(br)
	pDeleteObject.Call(rgn)

	text := getWindowText(dis.hwndItem)
	pSetBkMode.Call(dis.hdc, transparentBk)
	if disabled {
		pSetTextColor.Call(dis.hdc, colMuted)
	} else {
		pSetTextColor.Call(dis.hdc, colText)
	}
	if isPrimary {
		pSelectObject.Call(dis.hdc, a.fontBold)
	} else {
		pSelectObject.Call(dis.hdc, a.fontNormal)
	}
	rc := dis.rcItem
	pDrawTextW.Call(dis.hdc, uintptr(unsafe.Pointer(utf16Ptr(text))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingleLine)
}

func (a *appState) paintProgressBar(hdc uintptr) {
	r := a.progRect
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), a.brushBg)

	trackRgn, _, _ := pCreateRoundRectRgn.Call(uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom), uintptr(a.s(8)), uintptr(a.s(8)))
	trackBr, _, _ := pCreateSolidBrush.Call(colTrack)
	pFillRgn.Call(hdc, trackRgn, trackBr)
	pDeleteObject.Call(trackBr)
	pDeleteObject.Call(trackRgn)

	if a.progress > 0 {
		fillW := (r.right - r.left) * int32(a.progress) / 100
		if fillW < a.s(8) {
			fillW = a.s(8)
		}
		if r.left+fillW > r.right {
			fillW = r.right - r.left
		}
		fillCol := uint32(colBlurple)
		if a.progress >= 100 && a.installed {
			fillCol = colGreen
		}
		fillRgn, _, _ := pCreateRoundRectRgn.Call(uintptr(r.left), uintptr(r.top), uintptr(r.left+fillW), uintptr(r.bottom), uintptr(a.s(8)), uintptr(a.s(8)))
		fillBr, _, _ := pCreateSolidBrush.Call(uintptr(fillCol))
		pFillRgn.Call(hdc, fillRgn, fillBr)
		pDeleteObject.Call(fillBr)
		pDeleteObject.Call(fillRgn)
	}

	pSetBkMode.Call(hdc, transparentBk)
	pSetTextColor.Call(hdc, colText)
	pSelectObject.Call(hdc, a.fontBold)
	pctText := fmt.Sprintf("%d%%", a.progress)
	pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(utf16Ptr(pctText))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), dtCenter|dtVCenter|dtSingleLine)
}

func wndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	a := globalApp
	switch message {
	case wmAppUpdateUI:
		if a != nil {
			a.flushUI()
		}
		return 0

	case wmPaint:
		if a != nil {
			var ps paintStruct
			hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			var cr rect
			pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
			pFillRect.Call(hdc, uintptr(unsafe.Pointer(&cr)), a.brushBg)
			a.paintProgressBar(hdc)
			pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			return 0
		}

	case wmCtlColorStatic, wmCtlColorBtn:
		if a != nil {
			hdc := wParam
			pSetBkColor.Call(hdc, colBg)
			if lParam == a.hSubtitle || lParam == a.hStatusLbl {
				pSetTextColor.Call(hdc, colMuted)
			} else {
				pSetTextColor.Call(hdc, colText)
			}
			return a.brushBg
		}

	case wmCtlColorEdit:
		if a != nil {
			hdc := wParam
			pSetBkColor.Call(hdc, colSurface)
			pSetTextColor.Call(hdc, colText)
			return a.brushSurface
		}

	case wmDrawItem:
		if a != nil && lParam != 0 {
			dis := (*drawItemStruct)(unsafe.Pointer(lParam))
			a.drawOwnerButton(dis)
			return 1
		}

	case wmCommand:
		if a != nil {
			id := uint32(wParam & 0xFFFF)
			switch id {
			case idInstallBtn:
				a.startInstall()
			case idBrowseBtn:
				a.browseFolder()
			case idOpenDirBtn:
				dir := strings.TrimSpace(getWindowText(a.hPathEdit))
				if dir == "" {
					dir = patcher.DefaultInstallDir()
				}
				if _, err := os.Stat(dir); err == nil {
					_ = patcher.OpenFolder(dir)
				} else {
					_ = patcher.OpenFolder(filepath.Dir(dir))
				}
			}
		}
		return 0

	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}

// Run launches the native Windows dark-mode GUI installer.
func Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pSetProcessDPIAware.Call()
	pCoInitializeEx.Call(0, 0x2) // COINIT_APARTMENTTHREADED

	hInst, _, _ := pGetModuleHandleW.Call(0)
	cursor, _, _ := pLoadCursorW.Call(0, idcArrow)

	a := &appState{dpiScale: 1.0}
	globalApp = a
	a.brushBg, _, _ = pCreateSolidBrush.Call(colBg)
	a.brushSurface, _, _ = pCreateSolidBrush.Call(colSurface)

	className := utf16Ptr("DiscordPhoenixInstallerWnd")
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInst,
		hCursor:       cursor,
		hbrBackground: a.brushBg,
		lpszClassName: className,
	}
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	// Create hidden window first to query monitor DPI cleanly.
	style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox)
	hwnd, _, err := pCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16Ptr("Discord Phoenix Installer"))),
		uintptr(style),
		0, 0, 560, 560,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %v", err)
	}
	a.hwnd = hwnd

	// Enable Windows 10/11 dark titlebar.
	darkMode := uint32(1)
	pDwmSetWindowAttribute.Call(hwnd, 20, uintptr(unsafe.Pointer(&darkMode)), 4)

	if pGetDpiForWindow.Find() == nil {
		dpi, _, _ := pGetDpiForWindow.Call(hwnd)
		if dpi >= 96 {
			a.dpiScale = float64(dpi) / 96.0
		}
	}

	winW := a.s(560)
	winH := a.s(555)
	scrW, _, _ := pGetSystemMetrics.Call(smCxScreen)
	scrH, _, _ := pGetSystemMetrics.Call(smCyScreen)
	posX := (int32(scrW) - winW) / 2
	posY := (int32(scrH) - winH) / 2
	user32.NewProc("MoveWindow").Call(hwnd, uintptr(posX), uintptr(posY), uintptr(winW), uintptr(winH), 0)

	a.fontTitle = createFont(a.s(22), 700, "Segoe UI")
	a.fontBold = createFont(a.s(15), 600, "Segoe UI")
	a.fontNormal = createFont(a.s(14), 400, "Segoe UI")
	a.fontMono = createFont(a.s(13), 400, "Consolas")

	mkCtrl := func(cls, text string, st uint32, x, y, w, h int, id uintptr) uintptr {
		c, _, _ := pCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(utf16Ptr(cls))),
			uintptr(unsafe.Pointer(utf16Ptr(text))),
			uintptr(wsChild|wsVisible|st),
			uintptr(a.s(x)), uintptr(a.s(y)), uintptr(a.s(w)), uintptr(a.s(h)),
			hwnd, id, hInst, 0,
		)
		return c
	}

	// Title & subtitle
	hTitle := mkCtrl("STATIC", "Discord Phoenix Installer", 0, 24, 18, 496, 30, 0)
	setFont(hTitle, a.fontTitle)

	a.hSubtitle = mkCtrl("STATIC", "Проверка последней официальной сборки Windows x64…", 0, 24, 50, 496, 22, 0)
	setFont(a.hSubtitle, a.fontNormal)

	// Install path
	hPathLbl := mkCtrl("STATIC", "Папка установки:", 0, 24, 84, 496, 20, 0)
	setFont(hPathLbl, a.fontBold)

	a.hPathEdit = mkCtrl("EDIT", patcher.DefaultInstallDir(), wsBorder|wsTabStop|esAutoHScroll, 24, 108, 396, 28, idPathEdit)
	setFont(a.hPathEdit, a.fontNormal)

	a.hBrowseBtn = mkCtrl("BUTTON", "Обзор…", wsTabStop|bsOwnerDraw, 428, 107, 92, 30, idBrowseBtn)

	// Checkboxes (disable visual styles on checkboxes so dark text renders crisply on Windows 10/11)
	mkCheck := func(text string, y int, id uintptr, checked bool) uintptr {
		c := mkCtrl("BUTTON", text, wsTabStop|bsAutoCheckBox, 24, y, 496, 22, id)
		setFont(c, a.fontNormal)
		if pSetWindowTheme.Find() == nil {
			pSetWindowTheme.Call(c, uintptr(unsafe.Pointer(utf16Ptr(""))), uintptr(unsafe.Pointer(utf16Ptr(""))))
		}
		if checked {
			pSendMessageW.Call(c, bmSetCheck, bstChecked, 0)
		}
		return c
	}

	a.hChkExp = mkCheck("Включить Experiments в настройках Discord", 150, idChkExp, true)
	a.hChkRemove = mkCheck("Удалить старый Discord перед установкой", 178, idChkRemoveOld, true)
	a.hChkShortcut = mkCheck("Создать ярлыки на рабочем столе и в меню «Пуск»", 206, idChkShortcuts, true)
	a.hChkStartup = mkCheck("Добавить Discord Phoenix в автозагрузку Windows", 234, idChkStartup, true)
	a.hChkLaunch = mkCheck("Запустить Discord Phoenix после установки", 262, idChkLaunch, true)

	// Status + custom progress bar area
	a.hStatusLbl = mkCtrl("STATIC", "Готов к установке.", 0, 24, 298, 496, 20, 0)
	setFont(a.hStatusLbl, a.fontNormal)

	a.progRect = rect{
		left:   a.s(24),
		top:    a.s(322),
		right:  a.s(520),
		bottom: a.s(346),
	}

	// Log output
	a.hLogEdit = mkCtrl("EDIT", "", wsBorder|wsVScroll|esMultiline|esReadOnly|esAutoVScroll, 24, 358, 496, 100, idLogEdit)
	setFont(a.hLogEdit, a.fontMono)

	// Bottom buttons
	a.hInstallBtn = mkCtrl("BUTTON", "Установить Discord Phoenix", wsTabStop|bsOwnerDraw, 24, 470, 344, 38, idInstallBtn)
	a.hOpenDirBtn = mkCtrl("BUTTON", "Открыть папку", wsTabStop|bsOwnerDraw, 378, 470, 142, 38, idOpenDirBtn)

	pShowWindow.Call(hwnd, swShow)
	pUpdateWindow.Call(hwnd)

	// Fetch latest version info asynchronously on startup.
	go func() {
		pkg, err := patcher.GetLatestPackage(context.Background())
		a.queueUI(func() {
			if err != nil {
				a.pendingSubtitle = "Не удалось получить версию (проверьте интернет)"
			} else {
				a.pendingSubtitle = fmt.Sprintf("Доступна версия %s (Windows x64, %.1f МБ) • Open Source", pkg.Version, float64(pkg.Size)/(1024*1024))
			}
			a.hasSubtitle = true
		})
	}()

	var m msg
	for {
		ret, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	return nil
}
