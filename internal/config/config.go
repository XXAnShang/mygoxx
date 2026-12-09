// Package config loads and saves RestGuard's settings.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Bounds of the two lengths, in the units the window takes them in. The
// config stores the break in seconds whatever the window asked for.
const (
	WorkMinMinutes = 1
	WorkMaxMinutes = 480
	BreakMinMinute = 1
	BreakMaxMinute = 60
)

// Config is everything the app remembers between runs.
type Config struct {
	WorkMinutes        int  `json:"workMinutes"`
	BreakSeconds       int  `json:"breakSeconds"`
	Strict             bool `json:"strict"`
	AllowWinL          bool `json:"allowWinL"`
	EscapeHoldSeconds  int  `json:"escapeHoldSeconds"`
	SkipIfIdleSeconds  int  `json:"skipIfIdleSeconds"`
	OverlayAllDisplays bool `json:"overlayAllDisplays"`

	// AutoStartWork starts a focus period by itself at two times of day,
	// given as minutes from midnight.
	AutoStartWork bool `json:"autoStartWork"`
	AutoTime1     int  `json:"autoTime1"`
	AutoTime2     int  `json:"autoTime2"`
}

// Default returns the settings a first run starts with: 50 minutes of work,
// 3 minutes of rest, and no way out of a break by accident.
func Default() *Config {
	return &Config{
		WorkMinutes:        50,
		BreakSeconds:       180,
		Strict:             true,
		AllowWinL:          false,
		EscapeHoldSeconds:  5,
		SkipIfIdleSeconds:  180,
		OverlayAllDisplays: true,
		AutoStartWork:      false,
		AutoTime1:          9 * 60,
		AutoTime2:          13*60 + 30,
	}
}

// Dir is the folder RestGuard keeps its files in.
func Dir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "RestGuard")
}

func file() string { return filepath.Join(Dir(), "config.json") }

// Load reads the config, falling back to the defaults when it is missing or
// unreadable. Values out of range are clamped instead of refused.
func Load() *Config {
	c := Default()
	if b, err := os.ReadFile(file()); err == nil {
		_ = json.Unmarshal(b, c)
	}
	c.normalize()
	return c
}

// Save writes the config atomically, so a crash mid-write cannot leave a
// half-written file behind.
func (c *Config) Save() error {
	c.normalize()
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := file() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file())
}

func (c *Config) normalize() {
	c.WorkMinutes = clamp(c.WorkMinutes, WorkMinMinutes, WorkMaxMinutes)
	c.BreakSeconds = clamp(c.BreakSeconds, BreakMinMinute*60, BreakMaxMinute*60)
	c.EscapeHoldSeconds = clamp(c.EscapeHoldSeconds, 0, 30)
	c.SkipIfIdleSeconds = clamp(c.SkipIfIdleSeconds, 0, 3600)
	c.AutoTime1 = clamp(c.AutoTime1, 0, 23*60+59)
	c.AutoTime2 = clamp(c.AutoTime2, 0, 23*60+59)
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
