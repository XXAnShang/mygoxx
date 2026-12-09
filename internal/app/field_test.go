package app

import "testing"

// The field takes a number only when it is whole and in range: what is typed
// halfway, or out of range, must not reach the app.
func TestFieldValue(t *testing.T) {
	cases := []struct {
		text string
		lo   int
		hi   int
		want int
		ok   bool
	}{
		{"50", 1, 480, 50, true},
		{" 5 ", 1, 480, 5, true},
		{"480", 1, 480, 480, true},
		{"481", 1, 480, 0, false},
		{"", 1, 480, 0, false},
		{"4.5", 1, 480, 0, false},
		{"abc", 1, 480, 0, false},
		{"0", 1, 480, 0, false},
	}
	for _, c := range cases {
		got, ok := fieldValue(c.text, c.lo, c.hi)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("fieldValue(%q) = %d, %v; want %d, %v", c.text, got, ok, c.want, c.ok)
		}
	}
}

func TestClampInt(t *testing.T) {
	cases := []struct{ v, lo, hi, want int }{
		{0, 1, 60, 1},
		{61, 1, 60, 60},
		{30, 1, 60, 30},
		{-5, 1, 60, 1},
	}
	for _, c := range cases {
		if got := clampInt(c.v, c.lo, c.hi); got != c.want {
			t.Errorf("clampInt(%d, %d, %d) = %d; want %d", c.v, c.lo, c.hi, got, c.want)
		}
	}
}
