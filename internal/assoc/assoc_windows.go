//go:build windows

package assoc

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// Info describes one file type in the association UI.
type Info struct {
	Ext        string `json:"ext"`
	Group      string `json:"group"`
	Associated bool   `json:"associated"`
}

// GroupInfo groups extensions for display.
type GroupInfo struct {
	ID   string   `json:"id"`
	Exts []string `json:"exts"`
}

var groups = []GroupInfo{
	{ID: "audio", Exts: split("mp3 flac wav m4a aac ogg oga opus wma ape aiff aif dsf dff mka mpc wv tta ac3 dts amr au m4b caf alac ra spx")},
	{ID: "video", Exts: split("mp4 m4v mkv avi mov wmv flv webm ts m2ts mts mpg mpeg vob rmvb rm 3gp 3g2 ogv asf divx f4v mxf")},
	{ID: "photo", Exts: split("jpg jpeg jpe jfif png webp gif bmp tif tiff svg avif heic heif ico psd psb dng cr2 cr3 nef arw orf rw2 pef raf srw x3f 3fr erf kdc mrw nrw rwl sr2 srf dcr iiq")},
}

func split(s string) []string {
	out := []string{}
	for _, e := range strings.Fields(s) {
		out = append(out, "."+e)
	}
	return out
}

func progID(ext string) string {
	return "Lumina" + strings.ToLower(ext)
}

func knownExt(ext string) bool {
	e := strings.ToLower(ext)
	if !strings.HasPrefix(e, ".") {
		e = "." + e
	}
	for _, g := range groups {
		for _, x := range g.Exts {
			if x == e {
				return true
			}
		}
	}
	return false
}

func groupOf(ext string) string {
	e := strings.ToLower(ext)
	if !strings.HasPrefix(e, ".") {
		e = "." + e
	}
	for _, g := range groups {
		for _, x := range g.Exts {
			if x == e {
				return g.ID
			}
		}
	}
	return ""
}

// Groups returns the grouped extension catalogue.
func Groups() []GroupInfo { return groups }

// List reports the current association state for every supported extension.
func List(exe string) []Info {
	out := []Info{}
	for _, g := range groups {
		exts := append([]string(nil), g.Exts...)
		sort.Strings(exts)
		for _, ext := range exts {
			out = append(out, Info{Ext: ext, Group: g.ID, Associated: isAssociated(ext)})
		}
	}
	return out
}

func currentDefault(ext string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\`+ext, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("")
	if err != nil {
		return ""
	}
	return v
}

func userChoice(ext string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\`+ext+`\UserChoice`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("ProgId")
	if err != nil {
		return ""
	}
	return v
}

func isAssociated(ext string) bool {
	pid := progID(ext)
	return strings.EqualFold(currentDefault(ext), pid) || strings.EqualFold(userChoice(ext), pid)
}

// Apply associates or disassociates the given extensions for the current user.
func Apply(exe string, exts []string, on bool) error {
	if exe == "" {
		exe = os.Args[0]
	}
	exe, _ = filepath.Abs(exe)
	for _, raw := range exts {
		ext := strings.ToLower(raw)
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		if !knownExt(ext) {
			continue
		}
		if on {
			if err := associateOne(exe, ext); err != nil {
				return err
			}
		} else {
			disassociateOne(ext)
		}
	}
	refreshCapabilities(exe)
	notifyShell()
	return nil
}

func associateOne(exe, ext string) error {
	pid := progID(ext)
	base := `Software\Classes\` + pid
	cmdKey := base + `\shell\open\command`
	if err := writeString(cmdKey, "", `"`+exe+`" "%1"`); err != nil {
		return err
	}
	_ = writeString(base+`\DefaultIcon`, "", `"`+exe+`",0`)
	_ = writeString(base, "", "Lumina "+strings.ToUpper(strings.TrimPrefix(ext, "."))+" File")
	// Register as a candidate in "Open with".
	_ = writeString(`Software\Classes\Applications\Lumina.exe`, "FriendlyAppName", "Lumina")
	_ = writeString(`Software\Classes\Applications\Lumina.exe\SupportedTypes`, ext, "")
	_ = writeString(`Software\Classes\Applications\Lumina.exe\shell\open\command`, "", `"`+exe+`" "%1"`)
	_ = writeString(`Software\Classes\`+ext+`\OpenWithProgids`, pid, "")
	// Set the default ProgID for this user.
	if err := writeString(`Software\Classes\`+ext, "", pid); err != nil {
		return err
	}
	return nil
}

func disassociateOne(ext string) {
	pid := progID(ext)
	if strings.EqualFold(currentDefault(ext), pid) {
		if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\`+ext, registry.SET_VALUE); err == nil {
			_ = k.DeleteValue("")
			_ = k.Close()
		}
	}
	_ = deleteTree(`Software\Classes\` + pid)
	// Clear our OpenWithProgids entry.
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\`+ext+`\OpenWithProgids`, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(pid)
		_ = k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\Applications\Lumina.exe\SupportedTypes`, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(ext)
		_ = k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\Applications\Lumina.exe`, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue("FriendlyAppName")
		_ = k.Close()
	}
}

func writeString(path, name, val string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, val)
}

func deleteTree(path string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	subs, _ := k.ReadSubKeyNames(-1)
	_ = k.Close()
	for _, s := range subs {
		_ = deleteTree(path + `\` + s)
	}
	return registry.DeleteKey(registry.CURRENT_USER, path)
}

// refreshCapabilities rebuilds the Default Apps registration for Lumina.
func refreshCapabilities(exe string) {
	_ = writeString(`Software\Lumina\Capabilities`, "ApplicationName", "Lumina")
	_ = writeString(`Software\Lumina\Capabilities`, "ApplicationDescription", "Lumina media player")
	_ = writeString(`Software\Lumina\Capabilities`, "ApplicationIcon", `"`+exe+`",0`)
	// Rebuild FileAssociations from the extensions currently pointing at us.
	_ = deleteTree(`Software\Lumina\Capabilities\FileAssociations`)
	any := false
	for _, g := range groups {
		for _, ext := range g.Exts {
			if strings.EqualFold(currentDefault(ext), progID(ext)) {
				_ = writeString(`Software\Lumina\Capabilities\FileAssociations`, ext, progID(ext))
				any = true
			}
		}
	}
	if any {
		_ = writeString(`Software\RegisteredApplications`, "Lumina", `Software\Lumina\Capabilities`)
	} else {
		if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\RegisteredApplications`, registry.SET_VALUE); err == nil {
			_ = k.DeleteValue("Lumina")
			_ = k.Close()
		}
	}
}

func notifyShell() {
	shell32 := syscall.NewLazyDLL("shell32.dll")
	proc := shell32.NewProc("SHChangeNotify")
	proc.Call(0x08000000, 0, 0, 0) // SHCNE_ASSOCCHANGED
}

// Describe returns a short human label for a group id.
func Describe(group string) string {
	switch group {
	case "audio":
		return "Audio"
	case "video":
		return "Video"
	case "photo":
		return "Photos"
	}
	return group
}

var _ = syscall.Handle(0)
