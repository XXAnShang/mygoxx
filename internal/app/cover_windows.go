//go:build windows

package app

import (
	"os"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	coverUser32   = windows.NewLazySystemDLL("user32.dll")
	coverKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGetTopWindow        = coverUser32.NewProc("GetTopWindow")
	procGetWindow           = coverUser32.NewProc("GetWindow")
	procIsWindowVisible     = coverUser32.NewProc("IsWindowVisible")
	procGetWindowRect       = coverUser32.NewProc("GetWindowRect")
	procWindowPID           = coverUser32.NewProc("GetWindowThreadProcessId")
	procSetWindowPos        = coverUser32.NewProc("SetWindowPos")
	procGetForegroundWindow = coverUser32.NewProc("GetForegroundWindow")
	procSetForegroundWindow = coverUser32.NewProc("SetForegroundWindow")
	procBringWindowToTop    = coverUser32.NewProc("BringWindowToTop")
	procAttachThreadInput   = coverUser32.NewProc("AttachThreadInput")
	procGetCurrentThreadID  = coverKernel32.NewProc("GetCurrentThreadId")
)

const (
	gwHwndNext     = 2
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpNoActivate  = 0x0010
	hwndTopmost    = ^uintptr(0) // (HWND)-1
	minIntruderDim = 24          // a toast is a few hundred pixels wide; an 8px sliver is not worth a fight
)

// winRect is a screen rectangle in physical pixels.
type winRect struct{ left, top, right, bottom int }

func (r winRect) width() int  { return r.right - r.left }
func (r winRect) height() int { return r.bottom - r.top }

// overlap returns how many pixels the two rectangles share.
func overlap(a winRect, b mygo.Rectangle) int {
	left, top := maxInt(a.left, b.X), maxInt(a.top, b.Y)
	right, bottom := minInt(a.right, b.X+b.Width), minInt(a.bottom, b.Y+b.Height)
	if right <= left || bottom <= top {
		return 0
	}
	return (right - left) * (bottom - top)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func windowRect(h uintptr) winRect {
	var r struct{ left, top, right, bottom int32 }
	procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return winRect{int(r.left), int(r.top), int(r.right), int(r.bottom)}
}

func windowVisible(h uintptr) bool {
	ok, _, _ := procIsWindowVisible.Call(h)
	return ok != 0
}

func windowPID(h uintptr) uint32 {
	var pid uint32
	procWindowPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// topOver walks the z-order from the front and returns the first window drawn
// over area — the break screen's display — and whether that window is ours.
//
// Probing a few points used to be enough for the taskbar, which sits in a
// fixed strip along the bottom. A notification is a small floating window in
// a corner instead, so the stack is walked rather than guessed at: whatever
// ends up in front of a break screen is found, wherever it appears.
func topOver(area mygo.Rectangle) (hwnd uintptr, ours bool) {
	pid := uint32(os.Getpid())
	h, _, _ := procGetTopWindow.Call(0)
	for h != 0 {
		next, _, _ := procGetWindow.Call(h, gwHwndNext)
		if windowVisible(h) {
			r := windowRect(h)
			if r.width() >= minIntruderDim && r.height() >= minIntruderDim && overlap(r, area) > 0 {
				if windowPID(h) != pid {
					return h, false
				}
				// One of ours: only the break screen itself, which spans
				// the display, answers for this one.
				if r.width() >= area.Width && r.height() >= area.Height {
					return h, true
				}
			}
		}
		h = next
	}
	return 0, false
}

// screenCovered reports whether this program's break screen is what the
// desktop shows on that display, with nothing floating in front of it.
func screenCovered(area mygo.Rectangle) bool {
	_, ours := topOver(area)
	return ours
}

// raiseTopmost moves a window to the front of the topmost band in one call.
// Dropping and re-applying the topmost style does the same, but the window
// visibly steps out and back in, which reads as a flicker when something
// keeps pushing in front of a break screen.
func raiseTopmost(hwnd uintptr) {
	procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

// focusTop makes a break screen the foreground window. Besides the obvious —
// it is what the user is looking at — Windows holds notifications back only
// for the app that owns the foreground while covering the whole display, so
// being the active window is part of staying on top of them.
func focusTop(hwnd uintptr) {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == hwnd {
		return
	}
	cur, _, _ := procGetCurrentThreadID.Call()
	if fg != 0 && cur != 0 {
		if tid, _, _ := procWindowPID.Call(fg, 0); tid != 0 && tid != cur {
			// A window can only hand the foreground to a thread it is
			// attached to; this borrows the foreground thread briefly.
			procAttachThreadInput.Call(cur, tid, 1)
			procBringWindowToTop.Call(hwnd)
			procSetForegroundWindow.Call(hwnd)
			procAttachThreadInput.Call(cur, tid, 0)
			return
		}
	}
	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
}
