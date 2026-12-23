package app

import (
	"fmt"
	"log"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"restguard/internal/config"
	"restguard/internal/guard"
)

// Phase is where the cycle stands.
type Phase int

const (
	Idle Phase = iota
	Working
	Paused
	Breaking
)

// Snapshot is what a view reads for one frame. Everything else is private to
// the app, so a frame never sees half a state change.
type Snapshot struct {
	Phase        Phase
	Left         time.Duration
	WorkMinutes  int
	BreakSeconds int
	Strict       bool
	AutoStart    bool
	AutoOn       bool
	Auto1        int
	Auto2        int
	Today        int
	Round        int
	Focus        time.Duration
	GuardFailed  string
}

// The times of day the app is meant to work in, minutes from midnight:
// mornings from 8:30 to 12:00, afternoons from 13:30 to 18:30. Outside
// these windows a running focus period is stopped by itself, and a break
// that ends outside them leaves the app idle; nothing in the window shows
// the lunch gap, it is simply how the app behaves.
const (
	morningStart = 8*60 + 30
	morningEnd   = 12 * 60
	noonStart    = 13*60 + 30
	dayEndMinute = 18*60 + 30
)

// The break lengths the first automatic start of the day works with: the
// morning auto-start takes 8 minutes, and once that break is over the
// next start drops to 4 minutes for the rest of the day.
const (
	morningBreakSeconds = 8 * 60
	nextBreakSeconds    = 4 * 60
)

// firstStage follows the day's first round: the break after the first
// automatic start is 8 minutes, the break that follows it is 4 minutes, and
// after that the day's break length is left alone. The stage is kept with
// the tally so a restart in the middle of the first round does not lose it.
type firstStage int

const (
	firstNew     firstStage = iota // no automatic first start yet today
	firstPending                   // first round started; its break has not ended
	firstDone                      // first break ended; the rule is finished
)

// App is the whole application: the cycle, the windows it opens, and the
// settings it remembers.
type App struct {
	mu  sync.Mutex
	cfg *config.Config

	phase Phase
	end   time.Time
	left  time.Duration
	round int
	today int
	focus time.Duration

	// The day the tally belongs to, so a run that crosses midnight starts
	// counting again without a restart.
	day string
	// lastTick is when the clock last looked, which is how much of the
	// running period has gone by since.
	lastTick    time.Time
	savedMinute int

	// autoStart is the system's answer, not ours: the user may have turned
	// the entry off in Task Manager.
	autoStart bool

	// lastAuto is the auto-start time last fired, so the same minute does
	// not start the cycle twice.
	lastAuto string

	// firstStage follows today's first round. It is persisted with the
	// tally so an unexpected interruption or restart does not lose the
	// fact that the day's first break is still due.
	firstStage firstStage

	// locked is the session being locked. The clock runs regardless: the
	// countdown is wall time, and locking the screen neither pauses it nor
	// buys a way past a break. This only tells the tick to leave the break
	// screens alone while nobody can see them.
	locked      bool
	lockChecked time.Time

	sig      atomic.Value // string
	win      atomic.Value // *mygo.Window
	overlays atomic.Value // []breakWindow
	coverAt  time.Time    // when the break screens were last checked
	focusAt  time.Time    // when the foreground was last taken back
	guardErr atomic.Value // string
	tray     atomic.Value // *mygo.Tray

	started atomic.Bool
}

// New returns an app that runs on the given settings.
func New(cfg *config.Config) *App {
	a := &App{cfg: cfg}
	a.sig.Store("")
	a.guardErr.Store("")
	a.loadStats()
	return a
}

// Config is the settings the app runs on.
func (a *App) Config() *config.Config { return a.cfg }

// Attach gives the app its main window, which it then invalidates as the
// countdown moves.
func (a *App) Attach(w *mygo.Window) {
	a.win.Store(w)
	w.Invalidate()
}

// SetTray gives the app the tray icon, whose tooltip is the app's name.
func (a *App) SetTray(t *mygo.Tray) {
	a.tray.Store(t)
	a.setTrayTip()
}

// Start runs the clock. It must be called once, from the main thread after
// the window exists.
func (a *App) Start() {
	if a.started.Swap(true) {
		return
	}
	a.autoStart = mygo.App.OpenAtLogin()
	a.lastTick = time.Now()
	go func() {
		t := time.NewTicker(60 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			a.tick()
		}
	}()
}

// The things a tick can decide to do.
const (
	actNone = iota
	actBeginBreak
	actEndBreak
	actStop
	actStartWork
	actStartMorningWork
)

// decide reads the state and the clock and says what the tick should do.
// The caller holds the lock. It calls nothing outside the app's own state, so
// the working-day and auto-start rules can be tested against the clock alone.
func (a *App) decide(now time.Time) int {
	// The clock runs on wall time, lock screen included: a period or a
	// break that ran out while the machine was locked has still run out,
	// and the tick acts on it — the break screen simply waits behind the
	// lock until the session comes back.
	switch {
	case a.phase == Working && !now.Before(a.end):
		// Outside the working day — which includes Sunday — a period
		// that has run out stops instead of turning into a break. A
		// machine that slept through the evening wakes to an idle app,
		// not to a lock screen.
		if !inWorkDay(now) {
			return actStop
		}
		return actBeginBreak
	case a.phase == Breaking && !now.Before(a.end):
		return actEndBreak
	}

	// Sunday, and the hours outside 8:30–12:00 / 13:30–18:30: a focus
	// period, paused or running, stops.
	if (a.phase == Working || a.phase == Paused) && !inWorkDay(now) {
		return actStop
	}

	// At the chosen times of day an idle app starts focusing on its own,
	// but only inside the working day: a time in the lunch gap or after
	// the evening would be stopped by the rule above a heartbeat later,
	// so it does not fire at all.
	if a.cfg.AutoStartWork && a.phase == Idle && inWorkDay(now) {
		minute := now.Hour()*60 + now.Minute()
		fire := now.Format("2006-01-02") + "/" + strconv.Itoa(minute)
		if (minute == a.cfg.AutoTime1 || minute == a.cfg.AutoTime2) && a.lastAuto != fire {
			a.lastAuto = fire
			// The first round of the day opens with the longer break. It
			// is recognised by the day's break count, not by "first
			// auto-start of the morning", so an interrupted first round
			// still gets the rule when it is started again.
			if a.firstRoundLocked() {
				return actStartMorningWork
			}
			return actStartWork
		}
	}

	return actNone
}

func (a *App) tick() {
	now := time.Now()
	a.watchSession(now)

	a.mu.Lock()
	action := a.decide(now)

	breaking := a.phase == Breaking && !a.locked

	// A new day starts the tally over, whether or not anyone restarts the
	// app. The window is told below, through the signature.
	newDay := a.rollDay(now)

	a.accrue(now)
	saveMinute := false
	if m := int(a.focus / time.Minute); m != a.savedMinute {
		a.savedMinute = m
		saveMinute = true
	}
	sig := a.sigLocked(now)
	a.mu.Unlock()

	if newDay || saveMinute {
		go a.saveStats()
	}

	switch action {
	case actBeginBreak:
		a.BeginBreak()
		return
	case actEndBreak:
		a.finishBreak(false)
		return
	case actStop:
		a.Stop()
		return
	case actStartWork:
		a.startLaterAutoWork()
		return
	case actStartMorningWork:
		a.startMorningWork()
		return
	}

	if breaking {
		if v := a.overlays.Load(); v != nil {
			for _, bw := range v.([]breakWindow) {
				if bw.win != nil && !bw.win.IsDestroyed() {
					bw.win.Invalidate()
				}
			}
		}
		a.keepCovered(now)
	}
	if old, _ := a.sig.Load().(string); old != sig {
		a.sig.Store(sig)
		a.invalidateMain()
	}
}

// watchSession follows the session lock, twice a second. The clock itself
// does not care — it is wall time — but a break screen opened behind the
// lock screen has to be brought back in front when the session returns.
func (a *App) watchSession(now time.Time) {
	if now.Sub(a.lockChecked) < 500*time.Millisecond {
		return
	}
	a.lockChecked = now
	locked := sessionLocked()

	a.mu.Lock()
	was := a.locked
	a.locked = locked
	a.mu.Unlock()

	if was && !locked {
		// Back from the lock screen: a break in progress goes in front
		// again, with whatever time it has left.
		a.raiseOverlays()
	}
}

// accrue adds the time since the last look to the tally while the period
// runs. A gap of more than a few seconds is the machine having slept, which
// is not focus time. The caller holds the lock.
func (a *App) accrue(now time.Time) {
	if a.phase == Working {
		if d := now.Sub(a.lastTick); d > 0 && d < 3*time.Second {
			a.focus += d
		}
	}
	a.lastTick = now
}

// rollDay moves the tally to the day now is in, clearing it when the day
// changed with the app running. The caller holds the lock.
func (a *App) rollDay(now time.Time) bool {
	today := now.Format("2006-01-02")
	if a.day == today {
		return false
	}
	first := a.day == ""
	a.day = today
	if first {
		return false
	}
	a.today = 0
	a.focus = 0
	a.firstStage = firstNew
	return true
}

func (a *App) sigLocked(now time.Time) string {
	left := a.leftLocked(now)
	gf, _ := a.guardErr.Load().(string)
	return fmt.Sprintf("%d|%d|%d|%d|%v|%d|%d|%v|%s",
		a.phase, int(left/time.Second), a.cfg.WorkMinutes, a.cfg.BreakSeconds,
		a.cfg.Strict, a.today, int(a.focus/time.Minute), a.autoStart, gf)
}

func (a *App) leftLocked(now time.Time) time.Duration {
	switch a.phase {
	case Working, Breaking:
		d := a.end.Sub(now)
		if d < 0 {
			return 0
		}
		return d
	case Paused:
		return a.left
	default:
		return time.Duration(a.cfg.WorkMinutes) * time.Minute
	}
}

func (a *App) workDur() time.Duration { return time.Duration(a.cfg.WorkMinutes) * time.Minute }

// inWorkDay reports whether now is inside the hours the app is meant to
// work in: 8:30–12:00 and 13:30–18:30, Sunday excepted — the app does not
// start or enforce anything on a Sunday. It reads the clock only.
func inWorkDay(now time.Time) bool {
	if now.Weekday() == time.Sunday {
		return false
	}
	m := now.Hour()*60 + now.Minute()
	return (m >= morningStart && m < morningEnd) || (m >= noonStart && m < dayEndMinute)
}

// Snapshot copies the state a view needs.
func (a *App) Snapshot() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	gf, _ := a.guardErr.Load().(string)
	return Snapshot{
		Phase:        a.phase,
		Left:         a.leftLocked(time.Now()),
		WorkMinutes:  a.cfg.WorkMinutes,
		BreakSeconds: a.cfg.BreakSeconds,
		Strict:       a.cfg.Strict,
		AutoStart:    a.autoStart,
		AutoOn:       a.cfg.AutoStartWork,
		Auto1:        a.cfg.AutoTime1,
		Auto2:        a.cfg.AutoTime2,
		Today:        a.today,
		Round:        a.round,
		Focus:        a.focus,
		GuardFailed:  gf,
	}
}

// StartWork starts a work period from the top.
func (a *App) StartWork() { a.startWork() }

// startWork begins the period. If the day's first round has not begun yet,
// starting it manually counts as that first round too: its current break
// length is kept, and the first break ending still switches to 4 minutes.
func (a *App) startWork() {
	a.mu.Lock()
	statsChanged := a.markFirstPendingLocked()
	a.phase = Working
	a.end = time.Now().Add(a.workDur())
	a.mu.Unlock()
	if statsChanged {
		a.saveStats()
	}
	a.invalidateMain()
}

// firstRoundLocked reports whether the day's first round is still under
// way: no completed break is recorded and the first break has not ended yet.
// The caller holds the lock.
func (a *App) firstRoundLocked() bool {
	return a.today == 0 && a.firstStage != firstDone
}

// startMorningWork begins the day's first auto-started period with the
// longer break. If the first round was interrupted after its break length
// had already been chosen, the current value is kept so a manual edit made
// before the interruption is not overwritten.
func (a *App) startMorningWork() {
	a.mu.Lock()
	cfgChanged, statsChanged := a.beginFirstRoundLocked()
	a.phase = Working
	a.end = time.Now().Add(a.workDur())
	a.mu.Unlock()
	if cfgChanged {
		_ = a.cfg.Save()
	}
	if statsChanged {
		a.saveStats()
	}
	a.invalidateMain()
}

// startLaterAutoWork begins a later auto-start of the same day, which uses
// the ordinary break.
func (a *App) startLaterAutoWork() {
	a.mu.Lock()
	a.phase = Working
	a.end = time.Now().Add(a.workDur())
	a.mu.Unlock()
	a.invalidateMain()
}

// markFirstPendingLocked starts the day's first round when it has not
// begun yet. It reports whether the tally changed. The caller holds the
// lock and saves the tally after unlocking.
func (a *App) markFirstPendingLocked() bool {
	if a.today != 0 || a.firstStage != firstNew {
		return false
	}
	a.firstStage = firstPending
	return true
}

// beginFirstRoundLocked starts the day's first auto-started round: it marks
// the round as pending and switches to the longer break. The caller holds
// the lock and saves each changed file after unlocking.
func (a *App) beginFirstRoundLocked() (cfgChanged, statsChanged bool) {
	statsChanged = a.markFirstPendingLocked()
	if !statsChanged {
		return false, false
	}
	if a.cfg.BreakSeconds != morningBreakSeconds {
		a.cfg.BreakSeconds = morningBreakSeconds
		cfgChanged = true
	}
	return cfgChanged, statsChanged
}

// endFirstRoundLocked closes the day's first round when its break ends and
// switches the break length to 4 minutes for the rest of the day. A
// completed, aborted, stopped or skipped first break all end the round. It
// reports whether the config and the tally changed. The caller holds the
// lock and saves each changed file after unlocking.
func (a *App) endFirstRoundLocked() (cfgChanged, statsChanged bool) {
	if a.firstStage != firstPending {
		return false, false
	}
	a.firstStage = firstDone
	statsChanged = true
	if a.cfg.BreakSeconds != nextBreakSeconds {
		a.cfg.BreakSeconds = nextBreakSeconds
		cfgChanged = true
	}
	return cfgChanged, statsChanged
}

// TogglePause pauses a running period, or resumes a paused one.
func (a *App) TogglePause() {
	statsChanged := false
	a.mu.Lock()
	switch a.phase {
	case Working:
		a.left = a.end.Sub(time.Now())
		if a.left < 0 {
			a.left = 0
		}
		a.phase = Paused
	case Paused:
		a.phase = Working
		a.end = time.Now().Add(a.left)
	case Idle:
		statsChanged = a.markFirstPendingLocked()
		a.phase = Working
		a.end = time.Now().Add(a.workDur())
	}
	a.mu.Unlock()
	if statsChanged {
		a.saveStats()
	}
	a.invalidateMain()
}

// Stop ends the cycle and leaves the app idle. A break in progress is
// released first, so the keyboard comes back with the window.
func (a *App) Stop() {
	a.mu.Lock()
	wasBreaking := a.phase == Breaking
	cfgChanged, statsChanged := false, false
	if wasBreaking {
		cfgChanged, statsChanged = a.endFirstRoundLocked()
	}
	a.phase = Idle
	a.left = 0
	a.mu.Unlock()

	if cfgChanged {
		_ = a.cfg.Save()
	}
	if statsChanged {
		go a.saveStats()
	}
	if wasBreaking {
		guard.Disengage()
		mygo.RunOnMain(a.closeOverlays)
	}
	a.invalidateMain()
}

// BeginBreak starts a break now, whatever the clock says.
func (a *App) BeginBreak() {
	a.mu.Lock()
	if a.phase == Breaking {
		a.mu.Unlock()
		return
	}
	idleSkip := a.cfg.SkipIfIdleSeconds
	strict := a.cfg.Strict
	brk := time.Duration(a.cfg.BreakSeconds) * time.Second
	a.mu.Unlock()

	// Someone who left the desk does not need a break enforced at them.
	if idleSkip > 0 && mygo.Power.IdleTime() > time.Duration(idleSkip)*time.Second {
		a.mu.Lock()
		cfgChanged, statsChanged := a.endFirstRoundLocked()
		a.phase = Working
		a.end = time.Now().Add(a.workDur())
		a.mu.Unlock()
		if cfgChanged {
			_ = a.cfg.Save()
		}
		if statsChanged {
			go a.saveStats()
		}
		a.invalidateMain()
		return
	}

	a.mu.Lock()
	a.phase = Breaking
	a.end = time.Now().Add(brk)
	a.mu.Unlock()

	mygo.RunOnMain(a.openOverlays)

	// The window has nothing left to show once the break screen covers the
	// desktop, and a window nobody can click only clutters the taskbar, so
	// it is tucked into the tray for the length of the break.
	mygo.RunOnMain(a.tuckWindow)

	if strict {
		err := guard.Engage(guard.Options{
			EscapeHold:     time.Duration(a.cfg.EscapeHoldSeconds) * time.Second,
			OnEscape:       a.abortBreak,
			KeepForeground: a.raiseOverlays,
			BlockInput:     false,
			AllowWinL:      a.cfg.AllowWinL,
		})
		if err != nil {
			log.Println("guard:", err)
			a.guardErr.Store(err.Error())
		} else {
			a.guardErr.Store("")
		}
	}

	a.invalidateMain()
}

// abortBreak is the way out of a break: Esc held for the configured time.
func (a *App) abortBreak() {
	a.mu.Lock()
	breaking := a.phase == Breaking
	a.mu.Unlock()
	if !breaking {
		guard.Disengage()
		return
	}
	a.finishBreak(true)
}

func (a *App) finishBreak(aborted bool) {
	guard.Disengage()
	mygo.RunOnMain(a.closeOverlays)

	guard.RestoreForeground()

	a.mu.Lock()
	statsChanged := false
	if !aborted {
		a.today++
		a.round++
		statsChanged = true
	}
	cfgChanged, firstChanged := a.endFirstRoundLocked()
	if firstChanged {
		statsChanged = true
	}
	// A break that ends outside the working day leaves the app idle: the
	// keyboard is free again, and nothing starts counting again.
	if inWorkDay(time.Now()) {
		a.phase = Working
		a.end = time.Now().Add(a.workDur())
	} else {
		a.phase = Idle
		a.left = 0
	}
	a.mu.Unlock()

	if statsChanged {
		go a.saveStats()
	}
	if cfgChanged {
		_ = a.cfg.Save()
	}
	a.invalidateMain()
}

// SetStrict turns the input block on or off and remembers it.
func (a *App) SetStrict(on bool) {
	if a.cfg.Strict == on {
		return
	}
	a.cfg.Strict = on
	_ = a.cfg.Save()
	a.invalidateMain()
}

// SetAutoSchedule turns the self-starting schedule on or off and remembers
// the two times of day it fires at, in minutes from midnight.
func (a *App) SetAutoSchedule(on bool, t1, t2 int) {
	changed := a.cfg.AutoStartWork != on || a.cfg.AutoTime1 != t1 || a.cfg.AutoTime2 != t2
	if !changed {
		return
	}
	a.mu.Lock()
	a.lastAuto = "" // a changed schedule may fire again today
	a.mu.Unlock()
	a.cfg.AutoStartWork = on
	a.cfg.AutoTime1 = t1
	a.cfg.AutoTime2 = t2
	_ = a.cfg.Save()
	a.invalidateMain()
}

// SetAutoStart asks Windows to start the app at login, or not to. The
// system has the last word, so the switch shows what it did, not what was
// asked for.
func (a *App) SetAutoStart(on bool) {
	if err := mygo.App.SetOpenAtLogin(on); err != nil {
		log.Println("open at login:", err)
	}
	a.mu.Lock()
	a.autoStart = mygo.App.OpenAtLogin()
	a.mu.Unlock()
	a.invalidateMain()
}

// SetTiming stores the chosen work and break lengths.
func (a *App) SetTiming(workMinutes, breakSeconds int) {
	a.mu.Lock()
	changed := a.setTimingLocked(workMinutes, breakSeconds, time.Now())
	a.mu.Unlock()
	if !changed {
		return
	}
	_ = a.cfg.Save()
	a.invalidateMain()
}

// setTimingLocked applies the lengths the window reports. A run in progress
// keeps the time it has already put in, so retyping the work length does not
// restart the countdown. A manual change during the day's first round affects
// the upcoming break but does not cancel the one switch to 4 minutes after
// it; once that switch has happened, later manual edits stay for the rest of
// the day. The caller holds the lock and saves when changed.
func (a *App) setTimingLocked(workMinutes, breakSeconds int, now time.Time) bool {
	oldWork, oldBreak := a.cfg.WorkMinutes, a.cfg.BreakSeconds
	changed := false
	if oldWork != workMinutes {
		a.cfg.WorkMinutes = workMinutes
		changed = true
	}
	if oldBreak != breakSeconds {
		a.cfg.BreakSeconds = breakSeconds
		changed = true
	}
	if !changed {
		return false
	}

	if a.phase == Working && oldWork != workMinutes {
		elapsed := time.Duration(oldWork)*time.Minute - a.leftLocked(now)
		remaining := a.workDur() - elapsed
		if remaining < 0 {
			remaining = 0
		}
		a.end = now.Add(remaining)
	}
	return true
}

// Quit releases the block before the process ends.
func (a *App) Quit() {
	a.Release()
	mygo.App.Exit(0)
}

// Release lifts the input block and closes the break windows. It runs when
// the app is about to quit, by whatever route.
func (a *App) Release() {
	guard.Disengage()
	if v := a.overlays.Load(); v != nil {
		mygo.RunOnMain(a.closeOverlays)
	}
}

// HideWindow puts the window away, leaving the app in the tray.
func (a *App) HideWindow() {
	if v := a.win.Load(); v != nil {
		if w := v.(*mygo.Window); w != nil && !w.IsDestroyed() {
			w.Hide()
		}
	}
}

// tuckWindow puts the window into the tray as a break opens. The break
// screen covers every display, so the window has nothing left to show and no
// way to be clicked, and it stays there afterwards: the app is a tray
// resident, and the tray icon brings the window back when it is wanted.
func (a *App) tuckWindow() {
	v := a.win.Load()
	if v == nil {
		return
	}
	w, _ := v.(*mygo.Window)
	if w == nil || w.IsDestroyed() {
		return
	}
	if w.IsVisible() {
		w.Hide()
	}
}

func (a *App) ShowWindow() {
	if v := a.win.Load(); v != nil {
		if w := v.(*mygo.Window); w != nil && !w.IsDestroyed() {
			w.Show()
			w.Focus()
		}
	}
}

func (a *App) invalidateMain() {
	if v := a.win.Load(); v != nil {
		if w := v.(*mygo.Window); w != nil && !w.IsDestroyed() {
			w.Invalidate()
		}
	}
}

// setTrayTip gives the tray icon its one-line name. The tooltip is a fixed
// label: it does not follow the countdown or the running state.
func (a *App) setTrayTip() {
	if v := a.tray.Load(); v != nil {
		if t, _ := v.(*mygo.Tray); t != nil {
			t.SetToolTip("MyGo · RestGuard")
		}
	}
}

// raiseOverlays brings the break windows back to the front, and takes the
// foreground back with them.
func (a *App) raiseOverlays() {
	mygo.RunOnMain(func() {
		v := a.overlays.Load()
		if v == nil {
			return
		}
		screens := v.([]breakWindow)
		for _, bw := range screens {
			if bw.win == nil || bw.win.IsDestroyed() {
				continue
			}
			bw.win.Show()
			raiseTopmost(bw.win.NativeHandle())
		}
		for _, bw := range screens {
			if bw.win != nil && !bw.win.IsDestroyed() {
				focusTop(bw.win.NativeHandle())
				break
			}
		}
	})
}

// breakWindow is one display's break screen, and the area of the display it
// covers, which is where the taskbar can show through.
type breakWindow struct {
	win  *mygo.Window
	area mygo.Rectangle
}

// keepCovered puts a break screen back in front when something topmost has
// come over it. Two kinds of window do that: a monitor's taskbar, which
// climbs back to the front of the topmost band whenever it refreshes or the
// pointer touches it, and a notification, which is a small topmost window of
// its own and takes the corner with it.
//
// Raising alone is not always enough. Windows only holds notifications back
// for an app that owns the foreground while covering the whole display, so a
// break screen that lost the foreground to whatever the user was doing before
// gets a toast over it regardless of z-order. Reclaiming the foreground is
// therefore part of covering: it is a break, nobody else is meant to be
// working.
//
// The check runs often: at half a second the taskbar strip stayed visible
// long enough to read as "the taskbar hides later than the rest", and a toast
// only lives for a few seconds.
func (a *App) keepCovered(now time.Time) {
	if now.Sub(a.coverAt) < 90*time.Millisecond {
		return
	}
	a.coverAt = now

	v := a.overlays.Load()
	if v == nil {
		return
	}
	screens := v.([]breakWindow)
	var behind []breakWindow
	for _, bw := range screens {
		if bw.win == nil || bw.win.IsDestroyed() || screenCovered(bw.area) {
			continue
		}
		behind = append(behind, bw)
	}

	// The foreground is re-taken on a slower beat than the z-order is
	// checked: it only has to be ours before the next notification arrives,
	// and taking it is the one action here a user could notice.
	takeFocus := len(behind) > 0
	if !takeFocus && now.Sub(a.focusAt) >= time.Second {
		takeFocus = true
	}
	if !takeFocus {
		return
	}
	a.focusAt = now

	mygo.RunOnMain(func() {
		for _, bw := range behind {
			if bw.win.IsDestroyed() {
				continue
			}
			raiseTopmost(bw.win.NativeHandle())
		}
		// The primary break screen answers for the foreground; the other
		// displays are not being typed into.
		for _, bw := range screens {
			if bw.win != nil && !bw.win.IsDestroyed() {
				focusTop(bw.win.NativeHandle())
				break
			}
		}
	})
}

// nudgeTop moves every break screen to the front of the topmost band
// without asking whether it is hidden: a break starting has no time to
// spend on detective work, the taskbar just has to get out of the way.
func (a *App) nudgeTop() {
	v := a.overlays.Load()
	if v == nil {
		return
	}
	screens := v.([]breakWindow)
	if len(screens) == 0 {
		return
	}
	mygo.RunOnMain(func() {
		for _, bw := range screens {
			if bw.win == nil || bw.win.IsDestroyed() {
				continue
			}
			raiseTopmost(bw.win.NativeHandle())
		}
	})
}

// openOverlays covers every display with a break window.
func (a *App) openOverlays() {
	a.closeOverlays()

	var made []breakWindow
	for _, d := range mygo.Screen.Displays() {
		if !a.cfg.OverlayAllDisplays && !d.Primary {
			continue
		}
		w := mygo.NewWindow(mygo.WindowOptions{
			Title: "RestGuard",
			// A little past the display on every side: Windows 11 rounds
			// the corners of a frameless window, and the desktop must not
			// peek through them.
			X:                 d.Bounds.X - 8,
			Y:                 d.Bounds.Y - 8,
			Width:             d.Bounds.Width + 16,
			Height:            d.Bounds.Height + 16,
			Frameless:         true,
			AlwaysOnTop:       true,
			DisableClose:      true,
			DisableMinimize:   true,
			DisableMaximize:   true,
			DisableMove:       true,
			DisableResize:     true,
			DisableFullScreen: true,
			DisableShadow:     true,
			SkipTaskbar:       true,
			BackgroundColor:   "#0B1020",
			Content:           ui.View(a.OverlayView(d.Primary)),
		})
		if w == nil {
			continue
		}
		made = append(made, breakWindow{win: w, area: d.Bounds})
	}
	a.overlays.Store(made)
	for _, bw := range made {
		w := bw.win
		w.Show()
		// Every display has its own taskbar, and that taskbar is topmost
		// too. A window that was never activated can end up behind it, so
		// the topmost flag is put on again to move the window to the front
		// of that band.
		raiseTopmost(w.NativeHandle())
	}
	// Covering a display is only half of it: Windows holds notifications
	// back for the app that owns the foreground, and a window shown by a
	// background program does not get the foreground by asking. Taking it
	// here, while the break begins, is what keeps toasts off the screen.
	if len(made) > 0 {
		focusTop(made[0].win.NativeHandle())
	}

	// The taskbars climb back in front a moment later, as they refresh on
	// the desktop change. Nudging the break screens repeatedly through the
	// first second closes that gap, so the desktop and its taskbar go away
	// in one go rather than the strip lingering on screen.
	go func() {
		for i := 0; i < 10; i++ {
			time.Sleep(70 * time.Millisecond)
			a.nudgeTop()
		}
	}()
}

func (a *App) closeOverlays() {
	v := a.overlays.Load()
	a.overlays.Store([]breakWindow(nil))
	if v == nil {
		return
	}
	for _, bw := range v.([]breakWindow) {
		if bw.win != nil && !bw.win.IsDestroyed() {
			bw.win.Close()
		}
	}
}
