//go:build windows

package tray

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// Labels localises the tray menu.
type Labels struct {
	Tooltip   string
	Show      string
	PlayPause string
	Next      string
	Previous  string
	Overlay   string
	Quit      string
}

// Callbacks tells the app what the user clicked.
type Callbacks struct {
	Show           func()
	Quit           func()
	ToggleOverlay  func() bool // returns the new enabled state
	OverlayEnabled func() bool
	Action         func(string) // "prev" | "toggle" | "next"
}

// Icon is the notification-area icon plus its menu.
type Icon struct {
	mu   sync.Mutex
	hwnd uintptr
	nid  notifyIconDataW
	cb   Callbacks
	lb   Labels
}

// New creates the tray icon controller.
func New(cb Callbacks, labels Labels) *Icon {
	if labels.Tooltip == "" {
		labels.Tooltip = "Lumina"
	}
	return &Icon{cb: cb, lb: labels}
}

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procLoadIconW           = user32.NewProc("LoadIconW")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	procExtractIconExW      = shell32.NewProc("ExtractIconExW")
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

type point struct{ x, y int32 }

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uTimeout         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

const (
	nimAdd    = 0
	nimDelete = 2
	nifMsg    = 0x1
	nifIcon   = 0x2
	nifTip    = 0x4
	wmTray    = 0x8001

	idShow    = 1
	idPlay    = 2
	idNext    = 3
	idPrev    = 4
	idOverlay = 5
	idQuit    = 6
)

// Start adds the icon and runs the tray message loop.
func (t *Icon) Start() error {
	ready := make(chan error, 1)
	go t.run(ready)
	return <-ready
}

func (t *Icon) run(ready chan error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("LuminaTrayWnd")
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(t.wndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		ready <- fmt.Errorf("register tray class: %v", err)
		return
	}
	hwnd, _, err := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), 0, 0,
		0, 0, 0, 0, 0, 0, hInst, 0,
	)
	if hwnd == 0 {
		ready <- fmt.Errorf("create tray window: %v", err)
		return
	}
	t.mu.Lock()
	t.hwnd = hwnd
	t.mu.Unlock()

	nid := notifyIconDataW{
		uID:              1,
		uFlags:           nifMsg | nifIcon | nifTip,
		uCallbackMessage: wmTray,
		hWnd:             hwnd,
	}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	copy(nid.szTip[:], utf16(t.lb.Tooltip))
	nid.hIcon = t.loadIcon()

	ok, _, serr := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if ok == 0 {
		ready <- fmt.Errorf("Shell_NotifyIcon: %v", serr)
		return
	}
	t.mu.Lock()
	t.nid = nid
	t.mu.Unlock()

	ready <- nil

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// Stop removes the icon and ends the loop.
func (t *Icon) Stop() {
	t.mu.Lock()
	hwnd := t.hwnd
	nid := t.nid
	t.mu.Unlock()
	if hwnd != 0 {
		if nid.cbSize != 0 {
			procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		}
		procPostMessageW.Call(hwnd, 0x0010, 0, 0) // WM_CLOSE
	}
}

// SetLabels updates the menu strings at runtime.
func (t *Icon) SetLabels(l Labels) {
	t.mu.Lock()
	t.lb = l
	t.mu.Unlock()
}

func (t *Icon) loadIcon() uintptr {
	exe, _ := syscall.UTF16PtrFromString(exePath())
	var large, small uintptr
	procExtractIconExW.Call(uintptr(unsafe.Pointer(exe)), 0, uintptr(unsafe.Pointer(&large)), uintptr(unsafe.Pointer(&small)), 1)
	if small != 0 {
		return small
	}
	icon, _, _ := procLoadIconW.Call(0, 32512) // IDI_APPLICATION
	return icon
}

func (t *Icon) wndProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	if msg == wmTray {
		switch uint32(lparam) & 0xFFFF {
		case 0x0202, 0x0203: // WM_LBUTTONUP / DBLCLK
			if t.cb.Show != nil {
				t.cb.Show()
			}
		case 0x0205: // WM_RBUTTONUP
			t.showMenu(hwnd)
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func (t *Icon) showMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	t.mu.Lock()
	lb := t.lb
	t.mu.Unlock()

	enabled := true
	if t.cb.OverlayEnabled != nil {
		enabled = t.cb.OverlayEnabled()
	}
	t.appendItem(menu, idShow, lb.Show)
	t.appendItem(menu, idPlay, lb.PlayPause)
	t.appendItem(menu, idNext, lb.Next)
	t.appendItem(menu, idPrev, lb.Previous)
	t.appendItem(menu, 0, "")
	flags := uintptr(0x0)
	if enabled {
		flags = 0x8 // MF_CHECKED
	}
	t.appendItemFlags(menu, idOverlay, lb.Overlay, flags)
	t.appendItem(menu, 0, "")
	t.appendItem(menu, idQuit, lb.Quit)

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu, 0x0102, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	procDestroyMenu.Call(menu)

	switch int(cmd) {
	case idShow:
		if t.cb.Show != nil {
			t.cb.Show()
		}
	case idPlay:
		if t.cb.Action != nil {
			t.cb.Action("toggle")
		}
	case idNext:
		if t.cb.Action != nil {
			t.cb.Action("next")
		}
	case idPrev:
		if t.cb.Action != nil {
			t.cb.Action("prev")
		}
	case idOverlay:
		if t.cb.ToggleOverlay != nil {
			t.cb.ToggleOverlay()
		}
	case idQuit:
		if t.cb.Quit != nil {
			t.cb.Quit()
		}
	}
}

func (t *Icon) appendItem(menu uintptr, id uintptr, label string) {
	t.appendItemFlags(menu, id, label, 0)
}

func (t *Icon) appendItemFlags(menu uintptr, id uintptr, label string, flags uintptr) {
	text, _ := syscall.UTF16PtrFromString(label)
	procAppendMenuW.Call(menu, 0x0000|flags, id, uintptr(unsafe.Pointer(text)))
}

func utf16(s string) []uint16 {
	p, _ := syscall.UTF16FromString(s)
	return p
}

func exePath() string {
	buf := make([]uint16, syscall.MAX_PATH)
	n, _, _ := kernel32.NewProc("GetModuleFileNameW").Call(0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}
