//go:build !windows

package ffmpeg

import (
	"context"
	"os/exec"
)

type lowPrioKey struct{}

// WithLowPriority is a no-op outside Windows.
func WithLowPriority(ctx context.Context) context.Context {
	return ctx
}

// Command is a plain exec.CommandContext outside Windows.
func Command(ctx context.Context, exe string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, exe, args...)
}
