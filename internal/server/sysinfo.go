package server

import (
	"net/http"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

type memStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var procGlobalMemoryStatusEx = syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func systemMemoryMB() (total, avail int) {
	var ms memStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms))); r != 0 {
		return int(ms.TotalPhys / (1024 * 1024)), int(ms.AvailPhys / (1024 * 1024))
	}
	return 0, 0
}

func cpuName() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("ProcessorNameString")
	if err != nil {
		return ""
	}
	return v
}

// apiSystem reports CPU and memory so the photo viewer can pick a decoding
// strategy that fits the machine.
func (s *Server) apiSystem(w http.ResponseWriter, r *http.Request) {
	total, avail := systemMemoryMB()
	writeJSON(w, 200, map[string]any{
		"cpuCores": runtime.NumCPU(),
		"cpuName":  cpuName(),
		"ramTotal": total,
		"ramAvail": avail,
	})
}
