//go:build windows

package config

import (
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultLocale = kernel32.NewProc("GetUserDefaultLocaleName")
	procGetUserDefaultUILang = kernel32.NewProc("GetUserDefaultUILanguage")
)

func systemLanguage() string {
	// Preferred: full locale name (e.g. "zh-CN", "ja-JP").
	buf := make([]uint16, 85)
	ret, _, _ := procGetUserDefaultLocale.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if ret > 0 {
		if s := syscall.UTF16ToString(buf); s != "" {
			return s
		}
	}
	// Fallback: legacy LCID.
	lcid, _, _ := procGetUserDefaultUILang.Call()
	return lcidToTag(uint32(lcid))
}

func lcidToTag(lcid uint32) string {
	switch lcid & 0x3ff {
	case 0x04: // Chinese
		switch lcid {
		case 0x0404, 0x0c04, 0x1404:
			return "zh-TW"
		default:
			return "zh-CN"
		}
	case 0x11:
		return "ja-JP"
	case 0x12:
		return "ko-KR"
	case 0x07:
		return "de-DE"
	case 0x0c:
		return "fr-FR"
	case 0x10:
		return "it-IT"
	case 0x09:
		return "en-US"
	}
	return ""
}
