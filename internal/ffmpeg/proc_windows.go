//go:build windows

package ffmpeg

import (
	"context"
	"os/exec"
	"syscall"
)

type lowPrioKey struct{}

// WithLowPriority marks a context so spawned tools run below normal priority.
func WithLowPriority(ctx context.Context) context.Context {
	return context.WithValue(ctx, lowPrioKey{}, true)
}

const (
	createNoWindow           = 0x08000000
	belowNormalPriorityClass = 0x00004000
)

// Command builds an exec.Cmd that never opens a console window. Without
// CREATE_NO_WINDOW every ffprobe/ffmpeg call from a GUI process flashes a
// window, which is especially visible during library scans.
func Command(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, args...)
	flags := uint32(createNoWindow)
	if ctx != nil && ctx.Value(lowPrioKey{}) != nil {
		flags |= belowNormalPriorityClass
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
	return cmd
}
