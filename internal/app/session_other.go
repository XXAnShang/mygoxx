//go:build !windows

package app

// sessionLocked is Windows-only; elsewhere the clock never stops.
func sessionLocked() bool { return false }
