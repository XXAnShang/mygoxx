//go:build !windows

package app

import "github.com/egoist/mygo"

// screenCovered has nothing to check where the taskbar is not a topmost
// window of its own.
func screenCovered(mygo.Rectangle) bool { return true }

// raiseTopmost and focusTop are Windows z-order work; elsewhere the window
// manager keeps an always-on-top window where it was put.
func raiseTopmost(uintptr) {}

func focusTop(uintptr) {}
