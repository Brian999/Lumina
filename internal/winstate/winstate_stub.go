//go:build !windows

package winstate

// MainWindowHidden is only meaningful on Windows.
func MainWindowHidden(pid uint32) bool { return false }
