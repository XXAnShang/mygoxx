//go:build windows

package app

import "golang.org/x/sys/windows"

// OpenInputDesktop and CloseDesktop are all this needs: the input desktop
// cannot be opened while the lock screen owns the session.
var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	procOpenInputDesk = user32.NewProc("OpenInputDesktop")
	procCloseDesktop  = user32.NewProc("CloseDesktop")
)

const desktopSwitchDesktop = 0x0100

// sessionLocked reports whether the machine is locked, or on another secure
// desktop such as the Ctrl+Alt+Del screen.
func sessionLocked() bool {
	d, _, _ := procOpenInputDesk.Call(0, 0, desktopSwitchDesktop)
	if d == 0 {
		return true
	}
	procCloseDesktop.Call(d)
	return false
}
