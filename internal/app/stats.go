package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"restguard/internal/config"
)

// stats is the day's tally, kept across runs.
type stats struct {
	Day          string `json:"day"`
	Done         int    `json:"done"`
	FocusSeconds int    `json:"focusSeconds"`
}

func statsFile() string { return filepath.Join(config.Dir(), "stats.json") }

// loadStats reads today's tally. A file from another day starts over.
func (a *App) loadStats() {
	s := stats{}
	if b, err := os.ReadFile(statsFile()); err == nil {
		_ = json.Unmarshal(b, &s)
	}

	a.mu.Lock()
	a.day = time.Now().Format("2006-01-02")
	if s.Day == a.day {
		a.today = s.Done
		a.focus = time.Duration(s.FocusSeconds) * time.Second
		a.savedMinute = int(a.focus / time.Minute)
	}
	a.mu.Unlock()
}

// saveStats writes today's tally. It is called off the main thread.
func (a *App) saveStats() {
	a.mu.Lock()
	s := stats{
		Day:          time.Now().Format("2006-01-02"),
		Done:         a.today,
		FocusSeconds: int(a.focus.Seconds()),
	}
	a.mu.Unlock()

	if err := os.MkdirAll(config.Dir(), 0o755); err != nil {
		return
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	tmp := statsFile() + ".tmp"
	if os.WriteFile(tmp, b, 0o644) != nil {
		return
	}
	_ = os.Rename(tmp, statsFile())
}
