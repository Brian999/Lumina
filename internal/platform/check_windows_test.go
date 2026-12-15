//go:build windows

package platform

import "testing"

func TestSupportedVersion(t *testing.T) {
	cases := []struct {
		major, minor, build uint32
		want                bool
	}{
		{6, 3, 9600, false},   // Windows 8.1
		{10, 0, 15063, false}, // Windows 10 1703
		{10, 0, 17134, false}, // Windows 10 1803
		{10, 0, 17763, true},  // Windows 10 1809 (minimum)
		{10, 0, 19045, true},  // Windows 10 22H2
		{10, 0, 22631, true},  // Windows 11 23H2
		{10, 0, 26100, true},  // Windows 11 24H2+
	}
	for _, c := range cases {
		if got := supportedVersion(c.major, c.minor, c.build); got != c.want {
			t.Errorf("supportedVersion(%d.%d.%d) = %v, want %v", c.major, c.minor, c.build, got, c.want)
		}
	}
}
