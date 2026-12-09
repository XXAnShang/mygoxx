package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// The palette. RestGuard draws its own surfaces on a dark background, so the
// app looks the same whatever the system's appearance is.
var (
	colBg         = ui.Hex("#0F1115")
	colSurface    = ui.Hex("#171A21")
	colBorder     = ui.Hex("#242832")
	colText       = ui.Hex("#F2F4F8")
	colMuted      = ui.Hex("#8A93A6")
	colDim        = ui.Hex("#5F6A82")
	colAccent     = ui.Hex("#4F8CFF")
	colTrack      = ui.Hex("#1E2434")
	colTrackLight = ui.Hex("#223049")
	colAmber      = ui.Hex("#FFB020")
	colCloseHover = ui.Hex("#2A3140")
	colCloseDown  = ui.Hex("#3A4356")
	colOverlay    = ui.Hex("#0B1020")
)

// clock formats a duration as mm:ss, rounding up so the window never shows
// 00:00 while there is still time left.
func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int((d + 999*time.Millisecond) / time.Second)
	return fmt.Sprintf("%02d:%02d", secs/60, secs%60)
}

func statusLine(s Snapshot) string {
	switch s.Phase {
	case Working:
		return "专注中 " + clock(s.Left)
	case Paused:
		return "已暂停 " + clock(s.Left)
	case Breaking:
		return "休息中 " + clock(s.Left)
	default:
		return fmt.Sprintf("待开始 %d 分钟", s.WorkMinutes)
	}
}

func ringCaption(s Snapshot) string {
	switch s.Phase {
	case Breaking:
		return "休息中"
	case Paused:
		return "已暂停"
	case Working:
		return "下一次休息"
	default:
		return "准备开始"
	}
}

// ringFrac is the share of the current period still to run.
func ringFrac(s Snapshot) float32 {
	var total time.Duration
	switch s.Phase {
	case Working, Paused:
		total = time.Duration(s.WorkMinutes) * time.Minute
	case Breaking:
		total = time.Duration(s.BreakSeconds) * time.Second
	default:
		return 1
	}
	if total <= 0 {
		return 0
	}
	f := float32(s.Left) / float32(total)
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// drawRing draws a track and, on top of it, the part of it still to go. The
// arc starts at twelve o'clock and runs clockwise, as a clock does.
func drawRing(p *ui.Painter, cx, cy, radius, thick, frac float32, fg, bg ui.Color) {
	p.StrokePath((&ui.Path{}).Circle(cx, cy, radius), thick, bg)
	if frac <= 0 {
		return
	}
	if frac > 1 {
		frac = 1
	}
	arc := (&ui.Path{}).Circle(cx, cy, radius).Trim(0, frac)
	p.Transform(ui.Rotation(-90), cx, cy, func() {
		p.StrokePath(arc, thick, fg)
	})
}

// drawCentered draws s centered on (cx, cy). The painter places text by the
// top left corner of its line box, so both measurements are used.
func drawCentered(p *ui.Painter, cx, cy, size float32, text string, col ui.Color) {
	span := ui.Span{Text: text, Size: size, Color: col}
	w, h := p.MeasureText(0, span)
	p.Text(cx-w/2, cy-h/2, text, size, col)
}

func drawGlow(p *ui.Painter, r ui.Rect, strength uint8) {
	size := minF(r.W, r.H) * 1.7
	square := ui.Rect{
		X: r.X + (r.W-size)/2,
		Y: r.Y + (r.H-size)/2,
		W: size,
		H: size,
	}
	g := ui.RadialGradient{
		Stops: []ui.GradientStop{
			{Color: ui.RGBA(60, 92, 255, float32(strength)/255), At: 0},
			{Color: ui.RGBA(11, 16, 32, 0), At: 1},
		},
	}
	p.FillRadialGradient(square, g, size*0.42)
}

func minF(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func maxF(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
