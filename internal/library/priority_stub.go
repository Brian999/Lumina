//go:build !windows

package library

func enterLowPriority() {}

func leaveLowPriority() {}
