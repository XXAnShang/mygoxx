package app

import (
	"testing"
	"time"
)

// A run that crosses midnight starts the day over without a restart, and a
// run still inside one day keeps what it has.
func TestRollDay(t *testing.T) {
	before := time.Date(2026, 11, 19, 23, 59, 0, 0, time.Local)
	after := time.Date(2026, 11, 20, 0, 0, 1, 0, time.Local)

	a := &App{day: before.Format("2006-01-02"), today: 4, focus: 90 * time.Minute, firstStage: firstDone}

	if a.rollDay(before) {
		t.Fatal("same day rolled over")
	}
	if a.today != 4 || a.focus != 90*time.Minute || a.firstStage != firstDone {
		t.Fatalf("same day cleared the tally: %d, %v, stage %d", a.today, a.focus, a.firstStage)
	}

	if !a.rollDay(after) {
		t.Fatal("midnight did not roll over")
	}
	if a.today != 0 || a.focus != 0 || a.firstStage != firstNew {
		t.Fatalf("tally survived midnight: %d, %v, stage %d", a.today, a.focus, a.firstStage)
	}
	if a.day != "2026-11-20" {
		t.Fatalf("day is %q", a.day)
	}
}

// The first look of a run only takes note of the day: a tally loaded from
// the file belongs to it.
func TestRollDayFirstLook(t *testing.T) {
	a := &App{today: 2, focus: time.Hour}
	if a.rollDay(time.Date(2026, 11, 20, 9, 0, 0, 0, time.Local)) {
		t.Fatal("first look reported a rollover")
	}
	if a.today != 2 || a.focus != time.Hour {
		t.Fatalf("first look cleared the tally: %d, %v", a.today, a.focus)
	}
}

// Time counts as focus only while the period runs, a tick at a time, and a
// gap the size of a sleep does not.
func TestFocusAccrual(t *testing.T) {
	now := time.Now()
	a := &App{phase: Working, lastTick: now.Add(-90 * time.Millisecond)}
	a.accrue(now)
	if a.focus != 90*time.Millisecond {
		t.Fatalf("focus is %v", a.focus)
	}

	// A tick after a hibernation must not count the hours asleep.
	a.lastTick = now.Add(-4 * time.Hour)
	a.accrue(now)
	if a.focus != 90*time.Millisecond {
		t.Fatalf("sleep counted as focus: %v", a.focus)
	}

	// A paused period does not count, however long the pause.
	a.phase = Paused
	a.lastTick = now.Add(-time.Second)
	a.accrue(now)
	if a.focus != 90*time.Millisecond {
		t.Fatalf("paused time counted as focus: %v", a.focus)
	}
	if !a.lastTick.Equal(now) {
		t.Fatalf("lastTick is %v, want %v", a.lastTick, now)
	}
}
