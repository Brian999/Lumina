//go:build windows

package library

import (
	"runtime"
	"syscall"

	"golang.org/x/sys/windows"
)

var procSetThreadPriority = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadPriority")

// enterLowPriority pins the calling goroutine to its thread and drops that
// thread to THREAD_PRIORITY_LOWEST, so background indexing never competes with
// playback or the UI. Best effort: failures are ignored.
func enterLowPriority() {
	runtime.LockOSThread()
	if h, err := windows.GetCurrentThread(); err == nil {
		procSetThreadPriority.Call(uintptr(h), ^uintptr(1)) // -2
	}
}

func leaveLowPriority() {
	runtime.UnlockOSThread()
}
