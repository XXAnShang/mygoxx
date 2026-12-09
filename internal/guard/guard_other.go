//go:build !windows

package guard

// RestGuard's block is Windows-only; elsewhere it is a no-op so the app still
// builds and the break windows still show.

func install(bool) error { return nil }

func uninstall() {}

func blockInput(bool) {}

func captureForeground() {}

func restoreForeground() {}

func watch(stop chan struct{}) {}
