//go:build !windows

package server

import (
	"os"
	"path/filepath"
)

func picturesDir() string {
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, "Pictures")
}
