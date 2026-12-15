//go:build windows

package winstate

import (
	"os"
	"testing"
)

// Regression test for the callback-table leak: polling thousands of times must
// not exhaust syscall.NewCallback slots.
func TestPollManyTimes(t *testing.T) {
	for i := 0; i < 3000; i++ {
		_ = MainWindowHidden(uint32(os.Getpid()))
	}
}
