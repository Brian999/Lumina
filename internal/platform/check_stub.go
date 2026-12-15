//go:build !windows

package platform

// Check is a no-op outside Windows.
func Check() error { return nil }

// MissingWebView2 is always false outside Windows.
func MissingWebView2(err error) bool { return false }

// DownloadURL is empty outside Windows.
func DownloadURL() string { return "" }

// Diagnostics is empty outside Windows.
func Diagnostics() string { return "" }

// Fatal is a no-op outside Windows.
func Fatal(err error) {}

// OpenURL is a no-op outside Windows.
func OpenURL(url string) {}
