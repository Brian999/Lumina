//go:build windows

package main

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

var (
	user32                   = syscall.NewLazyDLL("user32.dll")
	shcore                   = syscall.NewLazyDLL("shcore.dll")
	procSystemParametersInfo = user32.NewProc("SystemParametersInfoW")
	procGetDpiForSystem      = user32.NewProc("GetDpiForSystem")
	procGetDpiForMonitor     = shcore.NewProc("GetDpiForMonitor")
	procMonitorFromPoint     = user32.NewProc("MonitorFromPoint")
)

type rect struct {
	Left, Top, Right, Bottom int32
}

// setDPIAwareness opts the process into per-monitor DPI awareness so that all
// size calculations below use real physical pixels where Windows reports them.
func setDPIAwareness() {
	if p := user32.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 == -4
		p.Call(uintptr(^uintptr(3)))
		return
	}
	if p := user32.NewProc("SetProcessDPIAware"); p.Find() == nil {
		p.Call()
	}
}

// dpiScale returns the effective scaling factor of the primary display.
func dpiScale() float64 {
	// The registry stores the user selected scaling (96, 120, 144, 192...).
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\Desktop`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetIntegerValue("LogPixels"); err == nil && v >= 96 {
			return float64(v) / 96.0
		}
	}
	// Fall back to the DPI reported for the primary monitor.
	if procGetDpiForMonitor.Find() == nil {
		const monitorDefaultToPrimary = 1
		const mdtEffectiveDPI = 0
		var point struct{ X, Y int32 }
		hmon, _, _ := procMonitorFromPoint.Call(uintptr(unsafe.Pointer(&point)), monitorDefaultToPrimary)
		var dpiX, dpiY uint32
		if hmon != 0 {
			r, _, _ := procGetDpiForMonitor.Call(hmon, mdtEffectiveDPI, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
			if r == 0 && dpiX >= 96 {
				return float64(dpiX) / 96.0
			}
		}
	}
	if procGetDpiForSystem.Find() == nil {
		if dpi, _, _ := procGetDpiForSystem.Call(); dpi >= 96 {
			return float64(dpi) / 96.0
		}
	}
	return 1
}

// workAreaLogical returns the primary monitor work area in logical (96 dpi) pixels.
func workAreaLogical() (int, int) {
	var r rect
	const spiGetWorkArea = 0x0030
	procSystemParametersInfo.Call(uintptr(spiGetWorkArea), 0, uintptr(unsafe.Pointer(&r)), 0)
	w := int(r.Right - r.Left)
	h := int(r.Bottom - r.Top)
	if w <= 0 || h <= 0 {
		return 1280, 800
	}
	scale := dpiScale()
	if scale < 1 {
		scale = 1
	}
	return int(float64(w) / scale), int(float64(h) / scale)
}
