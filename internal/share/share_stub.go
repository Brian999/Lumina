//go:build !windows

package share

// CopyFiles is a no-op outside Windows.
func CopyFiles(paths []string) error { return nil }

// CopyText is a no-op outside Windows.
func CopyText(text string) error { return nil }
