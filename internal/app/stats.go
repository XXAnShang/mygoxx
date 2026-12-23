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
	// FirstStage keeps the day's first-round progress across restarts, so
	// an interruption before the first break ends still gets the switch
	// to 4 minutes afterwards. Older files without it fall back to Done.
	FirstStage int `json:"firstStage,omitempty"`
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
	a.firstStage = firstNew
	if s.Day == a.day {
		a.today = s.Done
		a.focus = time.Duration(s.FocusSeconds) * time.Second
		a.savedMinute = int(a.focus / time.Minute)
		switch {
		case s.Done > 0 || s.FirstStage >= int(firstDone):
			a.firstStage = firstDone
		case s.FirstStage == int(firstPending):
			a.firstStage = firstPending
		}
	}
	a.mu.Unlock()
}

// saveStats writes today's tally. It is called off the main thread.
func (a *App) saveStats() {
	a.mu.Lock()
	stage := a.firstStage
	if a.today > 0 {
		stage = firstDone
	}
	s := stats{
		Day:          time.Now().Format("2006-01-02"),
		Done:         a.today,
		FocusSeconds: int(a.focus.Seconds()),
		FirstStage:   int(stage),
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
