//go:build windows

package share

import (
	"bytes"
	"encoding/binary"
	"errors"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procIsClipboardFmt   = user32.NewProc("IsClipboardFormatAvailable")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
)

const (
	cfHDrop       = 15
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

// CopyFiles puts one or more files on the Windows clipboard as CF_HDROP so
// they can be pasted into Explorer, chat apps and mail clients.
func CopyFiles(paths []string) error {
	var clean []string
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		clean = append(clean, abs)
	}
	if len(clean) == 0 {
		return errors.New("no files to share")
	}
	// DROPFILES (20 bytes) followed by a double-null-terminated UTF-16 list.
	var payload bytes.Buffer
	hdr := make([]byte, 20)
	binary.LittleEndian.PutUint32(hdr[0:4], 20)
	binary.LittleEndian.PutUint32(hdr[16:20], 1) // fWide = TRUE
	payload.Write(hdr)
	for _, p := range clean {
		u := syscall.StringToUTF16(p) // includes trailing NUL
		for _, c := range u {
			_ = binary.Write(&payload, binary.LittleEndian, c)
		}
	}
	_ = binary.Write(&payload, binary.LittleEndian, uint16(0))
	return setClipboard(cfHDrop, payload.Bytes())
}

// CopyText puts plain Unicode text on the clipboard.
func CopyText(text string) error {
	u := syscall.StringToUTF16(text)
	buf := make([]byte, len(u)*2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(buf[i*2:], c)
	}
	return setClipboard(cfUnicodeText, buf)
}

func setClipboard(format uintptr, data []byte) error {
	if len(data) == 0 {
		return errors.New("empty clipboard data")
	}
	h, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return err
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		procGlobalFree.Call(h)
		return errors.New("GlobalLock failed")
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	procGlobalUnlock.Call(h)
	// Clipboard may be briefly held by another process; retry a few times.
	ok := false
	for i := 0; i < 10; i++ {
		r, _, _ := procOpenClipboard.Call(0)
		if r != 0 {
			ok = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ok {
		procGlobalFree.Call(h)
		return errors.New("cannot open clipboard")
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	r, _, _ := procSetClipboardData.Call(format, h)
	if r == 0 {
		procGlobalFree.Call(h)
		return errors.New("SetClipboardData failed")
	}
	return nil
}
