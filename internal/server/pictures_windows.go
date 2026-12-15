//go:build windows

package server

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// picturesDir resolves the user's Windows Pictures known folder. This handles
// localized and OneDrive-redirected profiles, falling back to
// %USERPROFILE%\Pictures.
func picturesDir() string {
	if k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetStringValue("My Pictures"); err == nil && v != "" {
			p := os.ExpandEnv(v)
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				return p
			}
		}
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, "Pictures")
}
