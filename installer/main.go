//go:build windows

// Lumina simple installer / uninstaller.
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed Lumina.exe
var appPayload []byte

const (
	appName    = "Lumina"
	appVersion = "1.1.1"
	publisher  = "Brian / 布龙"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	procMB   = user32.NewProc("MessageBoxW")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
)

func msgBox(text, caption string, flags uint32) int {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString(caption)
	r, _, _ := procMB.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), uintptr(flags))
	return int(r)
}

func runHidden(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Env = os.Environ()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd.Run()
}

// runDetached starts a hidden helper process and returns without waiting, so
// this executable can exit and release its file lock before the helper deletes
// the install directory.
func runDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Env = os.Environ()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd.Start()
}

func defaultInstallDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "Programs", appName)
}

func createShortcuts(exe, dir string) {
	ps := `$ws = New-Object -ComObject WScript.Shell;
$targets = @($ws.SpecialFolders('Desktop'), $ws.SpecialFolders('Programs'));
foreach ($t in $targets) {
  if ($t) {
    $lnk = Join-Path $t 'Lumina.lnk';
    $sc = $ws.CreateShortcut($lnk);
    $sc.TargetPath = $env:LUMINA_EXE;
    $sc.WorkingDirectory = $env:LUMINA_DIR;
    $sc.IconLocation = ($env:LUMINA_EXE + ',0');
    $sc.Description = 'Lumina Media Library';
    $sc.Save();
  }
}`
	_ = runHidden("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
}

func removeShortcuts() {
	home := os.Getenv("USERPROFILE")
	appdata := os.Getenv("APPDATA")
	if home != "" {
		_ = os.Remove(filepath.Join(home, "Desktop", "Lumina.lnk"))
	}
	if appdata != "" {
		_ = os.Remove(filepath.Join(appdata, "Microsoft", "Windows", "Start Menu", "Programs", "Lumina.lnk"))
	}
}

func writeRegistry(exe, dir string) {
	key := `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\Lumina`
	add := func(name, typ, val string) {
		_ = runHidden("reg.exe", "add", key, "/v", name, "/t", typ, "/d", val, "/f")
	}
	add("DisplayName", "REG_SZ", appName)
	add("DisplayVersion", "REG_SZ", appVersion)
	add("Publisher", "REG_SZ", publisher)
	add("DisplayIcon", "REG_SZ", exe+",0")
	add("InstallLocation", "REG_SZ", dir)
	add("UninstallString", "REG_SZ", `"`+filepath.Join(dir, "Uninstall.exe")+`" -uninstall`)
	add("NoModify", "REG_DWORD", "1")
	add("NoRepair", "REG_DWORD", "1")
}

func deleteRegistry() {
	_ = runHidden("reg.exe", "delete", `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\Lumina`, "/f")
}

func install(dir string, silent, noShortcuts, noLaunch bool) error {
	if !silent {
		r := msgBox(fmt.Sprintf("安装 %s %s 到：\n%s\n\n将创建桌面与开始菜单快捷方式，可随时在“设置 → 应用”中卸载。\n\n是否继续？", appName, appVersion, dir), appName+" 安装", 0x4|0x40) // MB_YESNO|MB_ICONINFORMATION
		if r != 6 {
			return nil
		}
	}
	_ = runHidden("taskkill.exe", "/F", "/IM", "Lumina.exe")
	time.Sleep(300 * time.Millisecond)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	exe := filepath.Join(dir, "Lumina.exe")
	if err := os.WriteFile(exe, appPayload, 0o755); err != nil {
		return err
	}
	// Copy this installer as Uninstall.exe for later removal.
	if self, err := os.Executable(); err == nil {
		if data, err := os.ReadFile(self); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "Uninstall.exe"), data, 0o755)
		}
	}
	if !noShortcuts {
		createShortcuts(exe, dir)
	}
	writeRegistry(exe, dir)
	if !silent {
		msgBox(fmt.Sprintf("%s 已安装完成。\n\n程序位置：%s", appName, exe), appName, 0x40)
	}
	if !noLaunch {
		cmd := exec.Command(exe)
		cmd.Dir = dir
		_ = cmd.Start()
	}
	return nil
}

func uninstall(silent bool) {
	if !silent {
		r := msgBox("确定要卸载 Lumina 吗？\n\n将删除程序文件与快捷方式；媒体库、设置和缓存会保留。", "卸载 "+appName, 0x4|0x30)
		if r != 6 {
			return
		}
	}
	self, _ := os.Executable()
	dir := filepath.Dir(self)
	_ = runHidden("taskkill.exe", "/F", "/IM", "Lumina.exe")
	time.Sleep(300 * time.Millisecond)
	removeShortcuts()
	deleteRegistry()
	// Schedule directory removal after this process exits (detached so the
	// Uninstall.exe file lock is released before removal runs). Single quotes
	// avoid cmd.exe quoting pitfalls on paths containing spaces.
	ps := "Start-Sleep -Milliseconds 1500; Remove-Item -LiteralPath '" + strings.ReplaceAll(dir, "'", "''") + "' -Recurse -Force -ErrorAction SilentlyContinue"
	_ = runDetached("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	if !silent {
		msgBox("Lumina 已卸载。", appName, 0x40)
	}
}

func main() {
	silent := flag.Bool("silent", false, "no dialogs")
	noShortcuts := flag.Bool("noshortcuts", false, "skip shortcut creation")
	noLaunch := flag.Bool("nolaunch", false, "do not launch after install")
	dir := flag.String("dir", "", "install directory")
	doUninstall := flag.Bool("uninstall", false, "uninstall")
	flag.Parse()

	// Running the file named Uninstall.exe also enters uninstall mode.
	if strings.EqualFold(filepath.Base(os.Args[0]), "Uninstall.exe") && !hasFlag(os.Args[1:], "-uninstall") {
		*doUninstall = true
	}
	if *doUninstall {
		uninstall(*silent)
		return
	}
	installDir := *dir
	if installDir == "" {
		installDir = defaultInstallDir()
	}
	if err := install(installDir, *silent, *noShortcuts, *noLaunch); err != nil {
		if !*silent {
			msgBox("安装失败："+err.Error(), appName, 0x10)
		}
		os.Exit(1)
	}
}

func hasFlag(args []string, f string) bool {
	for _, a := range args {
		if strings.EqualFold(a, f) {
			return true
		}
	}
	return false
}

var _ = strconv.Itoa
