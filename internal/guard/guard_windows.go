//go:build windows

package guard

import (
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	whKeyboardLL = 13
	whMouseLL    = 14

	wmKeyDown    = 0x0100
	wmKeyUp      = 0x0101
	wmSysKeyDown = 0x0104
	wmSysKeyUp   = 0x0105
	wmQuit       = 0x0012

	hcAction = 0

	vkEscape = 0x1B
	vkLWin   = 0x5B
	vkRWin   = 0x5C
	vkL      = 0x4C
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procBlockInput          = user32.NewProc("BlockInput")

	procGetCurrentThreadId = kernel32.NewProc("GetCurrentThreadId")
	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
)

// msgStruct mirrors MSG, whose size GetMessage writes into.
type msgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ X, Y int32 }
	private uint32
}

var (
	hookMu  sync.Mutex
	kbHook  uintptr
	msHook  uintptr
	hookTID uint32

	allowWinLFlag  atomic.Bool
	winDown        atomic.Bool
	prevForeground atomic.Uintptr

	// The callbacks live for the process: the hooks hold pointers to them.
	kbCallback = syscall.NewCallback(keyboardProc)
	msCallback = syscall.NewCallback(mouseProc)
)

func install(allowWinL bool) error {
	allowWinLFlag.Store(allowWinL)
	ready := make(chan error, 1)
	go hookThread(ready)
	return <-ready
}

// hookThread owns the thread the hooks are installed on. Low-level hooks need
// a thread with a message loop, and the thread must not be rescheduled under
// them, hence LockOSThread.
func hookThread(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	tid, _, _ := procGetCurrentThreadId.Call()
	hookMu.Lock()
	hookTID = uint32(tid)
	hookMu.Unlock()

	kb, _, kerr := procSetWindowsHookExW.Call(uintptr(whKeyboardLL), kbCallback, 0, 0)
	if kb == 0 {
		// Some builds want the module whose code holds the procedure.
		hmod, _, _ := procGetModuleHandleW.Call(0)
		kb, _, kerr = procSetWindowsHookExW.Call(uintptr(whKeyboardLL), kbCallback, hmod, 0)
		if kb == 0 {
			ready <- kerr
			return
		}
	}
	ms, _, merr := procSetWindowsHookExW.Call(uintptr(whMouseLL), msCallback, 0, 0)
	if ms == 0 {
		procUnhookWindowsHookEx.Call(kb)
		ready <- merr
		return
	}

	hookMu.Lock()
	kbHook, msHook = kb, ms
	hookMu.Unlock()
	ready <- nil

	var msg msgStruct
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// keyboardProc swallows every key. It must stay short: Windows drops a
// low-level hook that takes longer than its timeout, around 300ms.
func keyboardProc(nCode int32, wParam, lParam uintptr) uintptr {
	if nCode != hcAction {
		return callNext(nCode, wParam, lParam)
	}
	vk := *(*uint32)(unsafe.Pointer(lParam))
	down := wParam == wmKeyDown || wParam == wmSysKeyDown

	switch vk {
	case vkLWin, vkRWin:
		winDown.Store(down)
	case vkEscape:
		escapeHeld(down)
		return 1
	case vkL:
		if allowWinLFlag.Load() && winDown.Load() {
			return callNext(nCode, wParam, lParam)
		}
	}
	return 1
}

func mouseProc(nCode int32, wParam, lParam uintptr) uintptr {
	if nCode != hcAction {
		return callNext(nCode, wParam, lParam)
	}
	return 1
}

func callNext(nCode int32, wParam, lParam uintptr) uintptr {
	r, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return r
}

func uninstall() {
	hookMu.Lock()
	kb, ms, tid := kbHook, msHook, hookTID
	kbHook, msHook, hookTID = 0, 0, 0
	hookMu.Unlock()

	if kb != 0 {
		procUnhookWindowsHookEx.Call(kb)
	}
	if ms != 0 {
		procUnhookWindowsHookEx.Call(ms)
	}
	if tid != 0 {
		procPostThreadMessageW.Call(uintptr(tid), uintptr(wmQuit), 0, 0)
	}
}

func captureForeground() {
	h, _, _ := procGetForegroundWindow.Call()
	prevForeground.Store(h)
}

func restoreForeground() {
	h := prevForeground.Swap(0)
	if h != 0 {
		procSetForegroundWindow.Call(h)
	}
}

func blockInput(on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	procBlockInput.Call(v)
}

// watch brings the break windows back when another window takes the focus,
// which is the only way past a topmost window without input.
func watch(stop chan struct{}) {
	go func() {
		t := time.NewTicker(400 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if !engaged.Load() {
					return
				}
				fg, _, _ := procGetForegroundWindow.Call()
				if fg == 0 {
					continue
				}
				var pid uint32
				windows.GetWindowThreadProcessId(windows.HWND(fg), &pid)
				if pid == uint32(os.Getpid()) {
					continue
				}
				if fn, ok := keepFocusFn.Load().(func()); ok && fn != nil {
					fn()
				}
			}
		}
	}()
}
