//go:build windows

package main

// The tray icon: shows Crew Link is running and what it's doing, and gives a menu (open, pause/resume, crew screen, quit).
// Plain Win32 calls through syscall — no extra libraries.

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClassExW       = user32.NewProc("RegisterClassExW")
	pCreateWindowExW        = user32.NewProc("CreateWindowExW")
	pDefWindowProcW         = user32.NewProc("DefWindowProcW")
	pGetMessageW            = user32.NewProc("GetMessageW")
	pTranslateMessage       = user32.NewProc("TranslateMessage")
	pDispatchMessageW       = user32.NewProc("DispatchMessageW")
	pPostQuitMessage        = user32.NewProc("PostQuitMessage")
	pPostMessageW           = user32.NewProc("PostMessageW")
	pDestroyWindow          = user32.NewProc("DestroyWindow")
	pCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	pAppendMenuW            = user32.NewProc("AppendMenuW")
	pSetMenuDefaultItem     = user32.NewProc("SetMenuDefaultItem")
	pTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	pDestroyMenu            = user32.NewProc("DestroyMenu")
	pSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	pGetCursorPos           = user32.NewProc("GetCursorPos")
	pLoadImageW             = user32.NewProc("LoadImageW")
	pLoadIconW              = user32.NewProc("LoadIconW")
	pGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	pRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	pShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")
	pGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmNull        = 0x0000
	wmClose       = 0x0010
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmLButtonUp   = 0x0202
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205
	wmApp         = 0x8000
	wmTrayCB      = wmApp + 1
	wmTrayRefresh = wmApp + 2

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2
	nifMsg    = 0x1
	nifIcon   = 0x2
	nifTip    = 0x4
	nifInfo   = 0x10
	niifUser  = 0x4

	mfString       = 0x0
	mfSeparator    = 0x800
	mfGrayed       = 0x1
	tpmReturnCmd   = 0x100
	tpmRightButton = 0x2
	tpmBottomAlign = 0x20

	cmdOpen   = 1
	cmdPause  = 2
	cmdCrew   = 3
	cmdQuit   = 4
	cmdStatus = 5
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GUIDItem         [16]byte
	HBalloonIcon     uintptr
}

type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type msg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	Private uint32
}

type tray struct {
	app       *App
	hwnd      uintptr
	icon      uintptr
	taskbarUp uint32 // "TaskbarCreated": Explorer restarted, add the icon again
	mu        sync.Mutex
	tip       string
	balloon   bool
	done      chan struct{}
}

var theTray *tray // the window procedure needs to find it

func copyUTF16(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	if len(u) > len(dst) {
		u = append(u[:len(dst)-1], 0)
	}
	copy(dst, u)
}

func (t *tray) nid(flags uint32) *notifyIconData {
	n := &notifyIconData{HWnd: t.hwnd, UID: 1, UFlags: flags, UCallbackMessage: wmTrayCB, HIcon: t.icon}
	n.CbSize = uint32(unsafe.Sizeof(*n))
	t.mu.Lock()
	copyUTF16(n.SzTip[:], t.tip)
	t.mu.Unlock()
	return n
}

func (t *tray) add() {
	n := t.nid(nifMsg | nifIcon | nifTip)
	pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(n)))
	if !t.balloon {
		t.balloon = true
		b := t.nid(nifInfo)
		copyUTF16(b.SzInfoTitle[:], "Crew Link is running")
		copyUTF16(b.SzInfo[:], "It lives here in the tray. Click the icon to see what it reads and sends; right-click to pause or quit.")
		b.DwInfoFlags = niifUser
		pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(b)))
	}
}

func (t *tray) statusLine() string {
	s := t.app.State()
	game := map[string]string{"connected": "In game", "waiting": "Waiting for you to spawn", "telemetry_off": "Telemetry is off", "no_game": "Game not found", "need_passphrase": "Needs the game's passphrase"}[s["conn"].(string)]
	if game == "" {
		game = "Waiting for Star Citizen"
	}
	share := "not linked"
	switch {
	case s["paused"] == true:
		share = "paused"
	case s["linked"] == true && s["conn"] == "connected":
		share = "sharing"
		if org, _ := s["share_org"].(string); org != "" {
			share = "sharing with " + org
		}
	case s["linked"] == true:
		share = "linked"
	}
	return game + " · " + share
}

func (t *tray) refreshTip() {
	t.mu.Lock()
	t.tip = "Crew Link — " + t.statusLine()
	t.mu.Unlock()
	pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(t.nid(nifTip))))
}

func appendItem(menu uintptr, flags uint32, id int, text string) {
	p, _ := syscall.UTF16PtrFromString(text)
	pAppendMenuW.Call(menu, uintptr(flags), uintptr(id), uintptr(unsafe.Pointer(p)))
}

func (t *tray) showMenu() {
	menu, _, _ := pCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer pDestroyMenu.Call(menu)
	paused := t.app.cfg.Get().Paused
	appendItem(menu, mfString|mfGrayed, cmdStatus, t.statusLine())
	appendItem(menu, mfSeparator, 0, "")
	appendItem(menu, mfString, cmdOpen, "Open Crew Link (what's read and sent)")
	if t.app.cfg.Get().Token != "" {
		if paused {
			appendItem(menu, mfString, cmdPause, "Resume sharing")
		} else {
			appendItem(menu, mfString, cmdPause, "Pause sharing")
		}
	}
	appendItem(menu, mfString, cmdCrew, "Open the crew screen")
	appendItem(menu, mfSeparator, 0, "")
	appendItem(menu, mfString, cmdQuit, "Quit Crew Link")
	pSetMenuDefaultItem.Call(menu, cmdOpen, 0)

	var pt struct{ X, Y int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(t.hwnd)
	cmd, _, _ := pTrackPopupMenu.Call(menu, tpmReturnCmd|tpmRightButton|tpmBottomAlign, uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	pPostMessageW.Call(t.hwnd, wmNull, 0, 0)
	switch cmd {
	case cmdOpen:
		openBrowser("http://" + uiAddr + "/")
	case cmdPause:
		_ = t.app.cfg.Update(func(c *Config) { c.Paused = !paused })
		t.refreshTip()
	case cmdCrew:
		openBrowser(t.app.web)
	case cmdQuit:
		t.app.Quit()
	}
}

func trayWndProc(hwnd, m, wparam, lparam uintptr) uintptr {
	t := theTray
	switch {
	case t != nil && uint32(m) == t.taskbarUp:
		t.add()
		return 0
	case m == wmTrayCB && t != nil:
		switch lparam & 0xffff {
		case wmLButtonUp, wmLButtonDbl:
			openBrowser("http://" + uiAddr + "/")
		case wmRButtonUp:
			t.showMenu()
		}
		return 0
	case m == wmTrayRefresh && t != nil:
		t.refreshTip()
		return 0
	case m == wmClose:
		if t != nil {
			pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(t.nid(0))))
		}
		pDestroyWindow.Call(hwnd)
		return 0
	case m == wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, m, wparam, lparam)
	return r
}

// runTray shows the tray icon until the app quits. It returns a channel closed once the icon is gone.
func runTray(app *App, stop <-chan struct{}) <-chan struct{} {
	t := &tray{app: app, done: make(chan struct{}), tip: "Crew Link — starting"}
	ready := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		defer close(t.done)
		hinst, _, _ := pGetModuleHandleW.Call(0)
		cls, _ := syscall.UTF16PtrFromString("CrewLinkTray")
		wc := wndClassEx{LpfnWndProc: syscall.NewCallback(trayWndProc), HInstance: hinst, LpszClassName: cls}
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		title, _ := syscall.UTF16PtrFromString("Crew Link")
		hwnd, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), 0, 0, 0, 0, 0, 0, 0, hinst, 0)
		if hwnd == 0 {
			ready <- false
			return
		}
		t.hwnd = hwnd
		cx, _, _ := pGetSystemMetrics.Call(49) // SM_CXSMICON
		cy, _, _ := pGetSystemMetrics.Call(50) // SM_CYSMICON
		t.icon, _, _ = pLoadImageW.Call(hinst, 1, 1 /* IMAGE_ICON */, cx, cy, 0)
		if t.icon == 0 {
			t.icon, _, _ = pLoadIconW.Call(0, 32512) // IDI_APPLICATION
		}
		tb, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		r, _, _ := pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tb)))
		t.taskbarUp = uint32(r)
		theTray = t
		t.add()
		ready <- true
		var m msg
		for {
			r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	if !<-ready {
		return t.done
	}
	go func() {
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				pPostMessageW.Call(t.hwnd, wmClose, 0, 0)
				return
			case <-tick.C:
				pPostMessageW.Call(t.hwnd, wmTrayRefresh, 0, 0)
			}
		}
	}()
	return t.done
}
