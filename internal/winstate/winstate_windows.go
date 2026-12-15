//go:build windows

package winstate

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32                = syscall.NewLazyDLL("user32.dll")
	procEnumWindows       = user32.NewProc("EnumWindows")
	procGetWindowThreadID = user32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible   = user32.NewProc("IsWindowVisible")
	procIsIconic          = user32.NewProc("IsIconic")
	procGetClassNameW     = user32.NewProc("GetClassNameW")

	queryMu    sync.Mutex
	queryPid   uint32
	queryFound bool
)

// A single callback is registered once. Creating a new syscall.NewCallback on
// every poll would slowly exhaust the Go runtime's fixed callback table and
// crash the process after a few minutes of runtime.
var windowCallback = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
	var p uint32
	procGetWindowThreadID.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	if p != queryPid {
		return 1
	}
	var class [64]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	if n == 0 || syscall.UTF16ToString(class[:n]) != "wailsWindow" {
		return 1
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	iconic, _, _ := procIsIconic.Call(hwnd)
	if vis != 0 && iconic == 0 {
		queryFound = true
		return 0
	}
	return 1
})

// MainWindowHidden reports true when this process has no visible, non-minimised
// application window. The tray/modal windows are hidden, so only the real
// "wailsWindow" counts.
func MainWindowHidden(pid uint32) bool {
	queryMu.Lock()
	queryPid = pid
	queryFound = false
	queryMu.Unlock()
	procEnumWindows.Call(windowCallback, 0)
	queryMu.Lock()
	found := queryFound
	queryMu.Unlock()
	return !found
}
