// Package guard keeps the keyboard and mouse away from the user for the
// length of a break, and hands them back afterwards.
//
// It works in layers, because no single one is enough on Windows:
//
//   - the break windows themselves stay on top and take the focus back;
//   - low-level keyboard and mouse hooks swallow every event;
//   - BlockInput, when the process may use it, stops input further down.
//
// Ctrl+Alt+Del is out of reach of all three: it is the system's own secure
// sequence, and nothing in user space may block it. Killing the process ends
// the hooks with it, so a broken break can never leave the machine locked.
package guard

import (
	"sync"
	"sync/atomic"
	"time"
)

// Options configures one engagement.
type Options struct {
	// EscapeHold is how long Esc must be held to end the break early. Zero
	// disables the way out.
	EscapeHold time.Duration
	// OnEscape is called, once, when the hold is reached. It runs on its own
	// goroutine.
	OnEscape func()
	// KeepForeground brings the break windows back in front. It is called
	// from a goroutine whenever another window takes the focus.
	KeepForeground func()
	// BlockInput asks for the system's own input block, which needs the
	// process to be elevated. It fails silently and the hooks remain.
	BlockInput bool
	// AllowWinL lets Win+L through, so the user can lock the session.
	AllowWinL bool
}

var (
	mu      sync.Mutex
	opts    *Options
	engaged atomic.Bool

	escDown   atomic.Int64
	escaped   atomic.Bool
	escapeFor atomic.Int64

	keepFocusFn atomic.Value // func()
	onEscapeFn  atomic.Value // func()

	// watchStop ends the watchdog goroutine. mu guards it.
	watchStop chan struct{}
)

// Engage starts blocking input. It is a no-op when a break is already
// guarded. An error means the hooks could not be installed; the break still
// runs, just without them.
func Engage(o Options) error {
	mu.Lock()
	defer mu.Unlock()
	if engaged.Load() {
		return nil
	}

	escDown.Store(0)
	escaped.Store(false)
	escapeFor.Store(int64(o.EscapeHold))
	keepFocusFn.Store(o.KeepForeground)
	onEscapeFn.Store(o.OnEscape)

	captureForeground()
	opts = &o
	if err := install(o.AllowWinL); err != nil {
		opts = nil
		return err
	}
	engaged.Store(true)

	stop := make(chan struct{})
	watchStop = stop
	watch(stop)

	if o.BlockInput {
		blockInput(true)
	}
	return nil
}

// Disengage stops blocking input. It is safe to call when nothing is engaged.
func Disengage() {
	mu.Lock()
	defer mu.Unlock()
	if !engaged.Load() {
		return
	}
	if watchStop != nil {
		close(watchStop)
		watchStop = nil
	}
	if opts != nil && opts.BlockInput {
		blockInput(false)
	}
	uninstall()
	engaged.Store(false)
	opts = nil
	keepFocusFn.Store(func() {})
	onEscapeFn.Store(func() {})
}

// RestoreForeground gives the focus back to the window that had it when the
// break began, so a break ends where the user left off.
func RestoreForeground() { restoreForeground() }

// Engaged reports whether input is being blocked.
func Engaged() bool { return engaged.Load() }

// escapeHeld is called by the keyboard hook for every Esc event, and reports
// whether the hold has just been reached.
func escapeHeld(down bool) bool {
	if down {
		if escDown.Load() == 0 {
			escDown.Store(time.Now().UnixNano())
		}
	} else {
		escDown.Store(0)
		return false
	}
	hold := time.Duration(escapeFor.Load())
	if hold <= 0 || escDown.Load() == 0 {
		return false
	}
	if time.Since(time.Unix(0, escDown.Load())) < hold {
		return false
	}
	if !escaped.CompareAndSwap(false, true) {
		return false
	}
	if fn, ok := onEscapeFn.Load().(func()); ok && fn != nil {
		go fn()
	}
	return true
}
