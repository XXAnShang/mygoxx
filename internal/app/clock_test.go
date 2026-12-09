package app

import (
	"testing"
	"time"
)

func TestParseClock(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"9:00", 540, true},
		{"13:00", 780, true},
		{"09:05", 545, true},
		{" 9:30 ", 570, true},
		{"0:00", 0, true},
		{"23:59", 1439, true},
		{"24:00", 0, false},
		{"9:60", 0, false},
		{"9", 0, false},
		{"", 0, false},
		{"nine", 0, false},
		{"9:", 0, false},
	}
	for _, c := range cases {
		got, ok := parseClock(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("parseClock(%q) = %d, %v; want %d, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestClockText(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{540, "9:00"},
		{780, "13:00"},
		{545, "9:05"},
		{0, "0:00"},
		{1439, "23:59"},
	}
	for _, c := range cases {
		if got := clockText(c.in); got != c.want {
			t.Errorf("clockText(%d) = %q; want %q", c.in, got, c.want)
		}
	}
}

func TestInWorkDay(t *testing.T) {
	// 2026-11-25 is a Wednesday; hours carry the case.
	cases := []struct {
		clock string
		want  bool
	}{
		{"08:29", false},
		{"08:30", true},
		{"11:59", true},
		{"12:00", false},
		{"13:29", false},
		{"13:30", true},
		{"18:00", true},
		{"18:29", true},
		{"18:30", false},
		{"19:00", false},
		{"23:00", false},
		{"03:00", false},
	}
	for _, c := range cases {
		tm, _ := parseClock(c.clock)
		now := time.Date(2026, 11, 25, tm/60, tm%60, 0, 0, time.Local)
		if got := inWorkDay(now); got != c.want {
			t.Errorf("inWorkDay(%s) = %v; want %v", c.clock, got, c.want)
		}
	}
}

func TestInWorkDaySunday(t *testing.T) {
	// 2026-12-06 is a Sunday: no hour of it counts, including the hours
	// that are inside the window on any other day.
	for _, clock := range []string{"08:30", "09:00", "11:00", "14:00", "19:00", "22:00"} {
		tm, _ := parseClock(clock)
		now := time.Date(2026, 12, 6, tm/60, tm%60, 0, 0, time.Local)
		if now.Weekday() != time.Sunday {
			t.Fatalf("test date is %v, not Sunday", now.Weekday())
		}
		if inWorkDay(now) {
			t.Errorf("inWorkDay(Sunday %s) = true; want false", clock)
		}
	}
}

func TestInWorkDaySaturday(t *testing.T) {
	// 2026-12-05 is a Saturday, which is still a working day.
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.Local)
	if now.Weekday() != time.Saturday {
		t.Fatalf("test date is %v, not Saturday", now.Weekday())
	}
	if !inWorkDay(now) {
		t.Error("inWorkDay(Saturday 09:00) = false; want true")
	}
}
