//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	webview2GUID = "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
	downloadURL  = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
)

// supportedVersion reports whether the host meets the documented minimum:
// Windows 10 version 1809 (build 17763) or any later Windows release.
func supportedVersion(major, minor, build uint32) bool {
	if major > 10 {
		return true
	}
	if major < 10 {
		return false
	}
	return build >= 17763
}

// Check reports whether the host satisfies Lumina's minimum requirements:
// Windows 10 1809+ plus the WebView2 Evergreen runtime.
func Check() error {
	major, minor, build := osVersion()
	if !supportedVersion(major, minor, build) {
		return fmt.Errorf("Lumina 需要 Windows 10 1809（内部版本 17763）或更高版本 / requires Windows 10 version 1809 (build 17763) or later (current %d.%d.%d).", major, minor, build)
	}
	if !webView2Installed() {
		return errWebView2
	}
	return nil
}

var errWebView2 = fmt.Errorf("未检测到 Microsoft Edge WebView2 运行时 / Microsoft Edge WebView2 Runtime not found.\nWindows 10 通常已内置；若被精简或卸载，请安装后重试。 / Install it and try again.")

// Diagnostics summarises the compatibility checks for support purposes.
func Diagnostics() string {
	major, minor, build := osVersion()
	return fmt.Sprintf("windows=%d.%d.%d webview2=%v", major, minor, build, webView2Installed())
}

// MissingWebView2 reports whether Check failed only because of WebView2.
func MissingWebView2(err error) bool { return err == errWebView2 }

// DownloadURL is the official Evergreen runtime page.
func DownloadURL() string { return downloadURL }

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
	procBox  = user32.NewProc("MessageBoxW")
	procExec = shell32.NewProc("ShellExecuteW")
	procRtl  = ntdll.NewProc("RtlGetVersion")
)

type osVersionInfo struct {
	size        uint32
	major       uint32
	minor       uint32
	build       uint32
	platformID  uint32
	csdVersion  [128]uint16
	suiteMask   uint16
	productType byte
	reserved    byte
}

func osVersion() (major, minor, build uint32) {
	var vi osVersionInfo
	vi.size = uint32(unsafe.Sizeof(vi))
	if r, _, _ := procRtl.Call(uintptr(unsafe.Pointer(&vi))); r == 0 {
		return vi.major, vi.minor, vi.build
	}
	return 0, 0, 0
}

func webView2Installed() bool {
	keys := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + webview2GUID},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + webview2GUID},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + webview2GUID},
	}
	for _, k := range keys {
		key, err := registry.OpenKey(k.root, k.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		pv, _, err := key.GetStringValue("pv")
		_ = key.Close()
		if err == nil && pv != "" && pv != "0.0.0.0" {
			return true
		}
	}
	// Fallback: the runtime payload directory.
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		if base == "" {
			continue
		}
		dir := filepath.Join(base, "Microsoft", "EdgeWebView", "Application")
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					return true
				}
			}
		}
	}
	return false
}

// Fatal shows a native message box. For a missing WebView2 runtime the user can
// open the official download page directly.
func Fatal(err error) {
	text := err.Error()
	flags := uint32(0x10) // MB_ICONERROR
	if MissingWebView2(err) {
		text += "\n\n是否打开官方下载页面？ / Open the official download page?"
		flags |= 0x04 // MB_YESNO
	}
	caption, _ := syscall.UTF16PtrFromString("Lumina")
	msg, _ := syscall.UTF16PtrFromString(text)
	r, _, _ := procBox.Call(0, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(caption)), uintptr(flags))
	if MissingWebView2(err) && r == 6 { // IDYES
		OpenURL(downloadURL)
	}
}

// OpenURL opens a link with the default browser.
func OpenURL(url string) {
	op, _ := syscall.UTF16PtrFromString("open")
	u, _ := syscall.UTF16PtrFromString(url)
	procExec.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(u)), 0, 0, 1)
}
