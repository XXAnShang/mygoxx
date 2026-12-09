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
	if got := a.decide(mon(9, 0)); got != actStartWork {
		t.Errorf("Monday 09:00 auto-start = %d; want actStartWork(%d)", got, actStartWork)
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
