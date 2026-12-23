package app

import (
	"testing"
	"time"

	"restguard/internal/config"
)

// Sunday 2026-12-06, Monday 2026-12-07, Saturday 2026-12-05.
func clockAt(y int, m time.Month, d, hour, min int) time.Time {
	return time.Date(y, m, d, hour, min, 0, 0, time.Local)
}

func testApp(phase Phase, end time.Time) *App {
	return &App{cfg: config.Default(), phase: phase, end: end}
}

func TestDecideSundayNothingRuns(t *testing.T) {
	sun := func(h, m int) time.Time { return clockAt(2026, 12, 6, h, m) }

	// A focus period that ran out at 22:00 on a Sunday stops; it does not
	// start a break. This is the evening lock screen that should never have
	// appeared: the clock ran out long after the working day ended.
	a := testApp(Working, sun(21, 58))
	if got := a.decide(sun(22, 0)); got != actStop {
		t.Errorf("Sunday 22:00, period expired = %d; want actStop(%d)", got, actStop)
	}

	// Still running, inside the hours that would count on any other day.
	a = testApp(Working, sun(10, 50))
	if got := a.decide(sun(10, 0)); got != actStop {
		t.Errorf("Sunday 10:00, period running = %d; want actStop(%d)", got, actStop)
	}

	// The auto-start does not fire, not even at its exact minute.
	a = testApp(Idle, time.Time{})
	a.cfg.AutoStartWork = true
	if got := a.decide(sun(9, 0)); got != actNone {
		t.Errorf("Sunday 09:00 auto-start = %d; want actNone(%d)", got, actNone)
	}
}

func TestDecideEveningExpiryStopsNotBreaks(t *testing.T) {
	mon := func(h, m int) time.Time { return clockAt(2026, 12, 7, h, m) }

	// The same case on a Monday: the machine slept from the afternoon to
	// 22:00, so the period is long expired and the day is over.
	a := testApp(Working, mon(14, 20))
	if got := a.decide(mon(22, 0)); got != actStop {
		t.Errorf("Monday 22:00, period expired = %d; want actStop(%d)", got, actStop)
	}

	// Inside the working day an expired period does begin the break.
	a = testApp(Working, mon(10, 30))
	if got := a.decide(mon(10, 31)); got != actBeginBreak {
		t.Errorf("Monday 10:31, period expired = %d; want actBeginBreak(%d)", got, actBeginBreak)
	}

	// The lunch gap counts as outside: a period running into it stops.
	a = testApp(Working, mon(12, 40))
	if got := a.decide(mon(12, 30)); got != actStop {
		t.Errorf("Monday 12:30, period running = %d; want actStop(%d)", got, actStop)
	}

	// A break that runs out at any hour still ends; that is what lifts the
	// keyboard block.
	a = testApp(Breaking, mon(23, 0))
	if got := a.decide(mon(23, 1)); got != actEndBreak {
		t.Errorf("Monday 23:01, break expired = %d; want actEndBreak(%d)", got, actEndBreak)
	}
}

func TestDecideAutoStartOnlyInsideTheDay(t *testing.T) {
	mon := func(h, m int) time.Time { return clockAt(2026, 12, 7, h, m) }

	a := testApp(Idle, time.Time{})
	a.cfg.AutoStartWork = true
	if got := a.decide(mon(9, 0)); got != actStartMorningWork {
		t.Errorf("Monday 09:00 auto-start = %d; want actStartMorningWork(%d)", got, actStartMorningWork)
	}

	// The same minute twice: the match fires once, not every 60 ms.
	if got := a.decide(mon(9, 0)); got != actNone {
		t.Errorf("Monday 09:00 second tick = %d; want actNone(%d)", got, actNone)
	}

	// A configured time in the lunch gap would be stopped a heartbeat
	// later, so it does not fire at all.
	a = testApp(Idle, time.Time{})
	a.cfg.AutoStartWork = true
	a.cfg.AutoTime1 = 12 * 60
	if got := a.decide(mon(12, 0)); got != actNone {
		t.Errorf("Monday 12:00 auto-start = %d; want actNone(%d)", got, actNone)
	}

	// Switched off, the schedule does nothing.
	a = testApp(Idle, time.Time{})
	a.cfg.AutoStartWork = false
	if got := a.decide(mon(9, 0)); got != actNone {
		t.Errorf("Monday 09:00 with auto off = %d; want actNone(%d)", got, actNone)
	}
}

func TestDecideAutoStartFirstThenLater(t *testing.T) {
	mon := func(h, m int) time.Time { return clockAt(2026, 12, 7, h, m) }
	tue := func(h, m int) time.Time { return clockAt(2026, 12, 8, h, m) }

	a := testApp(Idle, time.Time{})
	a.day = "2026-12-07"
	a.cfg.AutoStartWork = true

	// The day's first auto-start gets the long first-round break.
	if got := a.decide(mon(9, 0)); got != actStartMorningWork {
		t.Fatalf("Monday 09:00 auto-start = %d; want actStartMorningWork(%d)", got, actStartMorningWork)
	}

	// After the first break the rest of the day is an ordinary start.
	a.today = 1
	a.firstStage = firstDone
	a.phase = Idle
	if got := a.decide(mon(13, 30)); got != actStartWork {
		t.Errorf("Monday 13:30 auto-start = %d; want actStartWork(%d)", got, actStartWork)
	}

	// Midnight brings the first-round rule back.
	a.phase = Idle
	a.rollDay(tue(0, 1))
	if got := a.decide(tue(9, 0)); got != actStartMorningWork {
		t.Errorf("Tuesday 09:00 auto-start = %d; want actStartMorningWork(%d)", got, actStartMorningWork)
	}
}

func TestDecideInterruptedFirstRoundStillFirst(t *testing.T) {
	mon := func(h, m int) time.Time { return clockAt(2026, 12, 7, h, m) }

	// Restarted mid-day with no break completed yet: the first break is
	// still due, so the next auto-start is the day's first round again.
	a := testApp(Idle, time.Time{})
	a.cfg.AutoStartWork = true
	if got := a.decide(mon(13, 30)); got != actStartMorningWork {
		t.Errorf("Monday 13:30 after restart = %d; want actStartMorningWork(%d)", got, actStartMorningWork)
	}

	// The first round was marked pending before the restart. Starting it
	// again keeps the existing length and still ends with the 4-minute
	// switch.
	b := testApp(Idle, time.Time{})
	b.cfg.AutoStartWork = true
	b.firstStage = firstPending
	b.lastAuto = ""
	if got := b.decide(mon(13, 30)); got != actStartMorningWork {
		t.Errorf("Monday 13:30 resuming first round = %d; want actStartMorningWork(%d)", got, actStartMorningWork)
	}
	if cfgChanged, statsChanged := b.beginFirstRoundLocked(); cfgChanged || statsChanged {
		t.Fatalf("resuming first round changed state: cfg %v, stats %v", cfgChanged, statsChanged)
	}

	// The first break already ended early (rest count is still 0): a later
	// auto-start is an ordinary one, not another first round.
	c := testApp(Idle, time.Time{})
	c.cfg.AutoStartWork = true
	c.firstStage = firstDone
	if got := c.decide(mon(13, 30)); got != actStartWork {
		t.Errorf("Monday 13:30 after first round = %d; want actStartWork(%d)", got, actStartWork)
	}
}

func TestFirstBreakSwitchesToShort(t *testing.T) {
	a := &App{cfg: config.Default()}

	if !a.firstRoundLocked() {
		t.Fatal("fresh day is not the first round")
	}
	if cfgChanged, statsChanged := a.beginFirstRoundLocked(); !cfgChanged || !statsChanged || a.cfg.BreakSeconds != 8*60 || a.firstStage != firstPending {
		t.Fatalf("first round = %d sec, stage %d, changed %v/%v; want 480, pending, true/true",
			a.cfg.BreakSeconds, a.firstStage, cfgChanged, statsChanged)
	}
	// Beginning the already pending first round changes nothing.
	if cfg, stats := a.beginFirstRoundLocked(); cfg || stats || a.cfg.BreakSeconds != 8*60 || a.firstStage != firstPending {
		t.Fatalf("second begin changed state: %d sec, stage %d", a.cfg.BreakSeconds, a.firstStage)
	}

	if cfgChanged, statsChanged := a.endFirstRoundLocked(); !cfgChanged || !statsChanged || a.cfg.BreakSeconds != 4*60 || a.firstStage != firstDone {
		t.Fatalf("after first break = %d sec, stage %d, changed %v/%v; want 240, done, true/true",
			a.cfg.BreakSeconds, a.firstStage, cfgChanged, statsChanged)
	}
	// Once finished, the automatic rule does nothing more.
	if cfg, stats := a.endFirstRoundLocked(); cfg || stats {
		t.Fatal("first-round rule ran twice")
	}
	a.cfg.BreakSeconds = 180
	if cfg, stats := a.endFirstRoundLocked(); cfg || stats || a.cfg.BreakSeconds != 180 {
		t.Fatalf("later break changed break to %d; want 180", a.cfg.BreakSeconds)
	}

	// First break ending when the length is already 4 minutes (for example
	// after a manual edit) only records the stage; nothing to save in config.
	b := &App{cfg: config.Default()}
	b.beginFirstRoundLocked()
	b.cfg.BreakSeconds = 4 * 60
	if cfgChanged, statsChanged := b.endFirstRoundLocked(); cfgChanged || !statsChanged || b.cfg.BreakSeconds != 4*60 {
		t.Fatalf("4-minute first break changed %v/%v, break %d; want false/true, 240",
			cfgChanged, statsChanged, b.cfg.BreakSeconds)
	}
}

func TestManualBreakChangeStillGetsShortSwitch(t *testing.T) {
	now := clockAt(2026, 12, 7, 9, 5)
	a := &App{cfg: config.Default(), phase: Working, end: now.Add(50 * time.Minute)}
	a.beginFirstRoundLocked()

	// Typing 6 minutes during the first round changes the upcoming break,
	// but does not cancel the automatic switch to 4 after it.
	if !a.setTimingLocked(50, 6*60, now) {
		t.Fatal("break change reported no change")
	}
	if a.cfg.BreakSeconds != 6*60 || a.firstStage != firstPending {
		t.Fatalf("manual break = %d, stage %d; want 360, pending", a.cfg.BreakSeconds, a.firstStage)
	}
	if cfgChanged, statsChanged := a.endFirstRoundLocked(); !cfgChanged || !statsChanged || a.cfg.BreakSeconds != 4*60 || a.firstStage != firstDone {
		t.Fatalf("after first break = %d, stage %d, changed %v/%v; want 240, done, true/true",
			a.cfg.BreakSeconds, a.firstStage, cfgChanged, statsChanged)
	}
	// The day stays at 4 minutes; the old 6 does not return.
	if cfg, stats := a.endFirstRoundLocked(); cfg || stats || a.cfg.BreakSeconds != 4*60 {
		t.Fatalf("later break = %d; want 240", a.cfg.BreakSeconds)
	}
	// A manual edit after the rule finished stays for the rest of the day.
	if !a.setTimingLocked(50, 5*60, now) || a.cfg.BreakSeconds != 5*60 {
		t.Fatalf("manual edit after rule = %d; want 300", a.cfg.BreakSeconds)
	}
	if cfg, stats := a.endFirstRoundLocked(); cfg || stats || a.cfg.BreakSeconds != 5*60 {
		t.Fatalf("rule changed after manual edit: %d; want 300", a.cfg.BreakSeconds)
	}

	// Changing only the work length leaves the pending first round alone.
	b := &App{cfg: config.Default(), phase: Working, end: now.Add(50 * time.Minute)}
	b.beginFirstRoundLocked()
	if changed := b.setTimingLocked(45, 8*60, now); !changed || b.firstStage != firstPending {
		t.Fatalf("work change cleared first round: changed %v, stage %d", changed, b.firstStage)
	}
}

func TestDecideLockedClockStillRuns(t *testing.T) {
	mon := func(h, m int) time.Time { return clockAt(2026, 12, 7, h, m) }

	// Locking the screen does not stop the clock: an expired focus period
	// still begins its break, and an expired break still ends.
	a := testApp(Working, mon(10, 30))
	a.locked = true
	if got := a.decide(mon(10, 31)); got != actBeginBreak {
		t.Errorf("locked, period expired = %d; want actBeginBreak(%d)", got, actBeginBreak)
	}

	a = testApp(Breaking, mon(10, 30))
	a.locked = true
	if got := a.decide(mon(10, 33)); got != actEndBreak {
		t.Errorf("locked, break expired = %d; want actEndBreak(%d)", got, actEndBreak)
	}
}
