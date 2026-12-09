package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// OverlayView is one display's break screen. The primary display carries the
// countdown; the others are only atmosphere — a glow and nothing else — so the
// eye is not pulled to two numbers at once.
func (a *App) OverlayView(primary bool) func(*ui.Context) {
	return func(c *ui.Context) {
		s := a.Snapshot()

		ui.Box(c).Fill().Background(colOverlay).Draw(func(p *ui.Painter, r ui.Rect) {
			drawGlow(p, r, 40)

			if !primary {
				return
			}

			cx := r.X + r.W/2
			cy := r.Y + r.H/2
			radius := maxF(minF(r.W, r.H)*0.19, 96)

			ring := colAccent
			if s.Left <= 5*time.Second {
				ring = colAmber
			}
			drawRing(p, cx, cy, radius, maxF(radius*0.075, 6), ringFrac(s), ring, colTrackLight)

			drawCentered(p, cx, cy-radius-56, maxF(radius*0.18, 15), "休息一下，看看远处", colMuted)

			drawCentered(p, cx, cy-radius*0.16, radius*0.78, fmt.Sprintf("%d", secsLeft(s.Left)), colText)
			drawCentered(p, cx, cy+radius*0.44, maxF(radius*0.15, 13), "秒", colMuted)

			hint := "吸气 4 秒 · 屏息 4 秒 · 呼气 6 秒"
			if s.Left <= 5*time.Second {
				hint = "即将结束"
			}
			drawCentered(p, cx, cy+radius+48, maxF(radius*0.13, 12), hint, colDim)

			p.Text(r.X+56, r.Y+r.H-56, roundLine(s), 12, colMuted)
		})
	}
}

// secsLeft rounds up, so the last second still shows 1 rather than 0.
func secsLeft(d time.Duration) int {
	if d < 0 {
		d = 0
	}
	return int((d + 999*time.Millisecond) / time.Second)
}

func roundLine(s Snapshot) string {
	n := s.Round + 1
	return fmt.Sprintf("第 %d 轮 · 休息 %s", n, breakText(s.BreakSeconds))
}
