package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"restguard/internal/config"
)

// HomeView is the window: the clock, the two choices, and the button that
// runs the cycle.
func (a *App) HomeView(c *ui.Context) {
	// The app is dark whatever the system does, so the widgets are too.
	c.SetTheme(ui.DarkTheme())

	s := a.Snapshot()

	work := s.WorkMinutes
	breakMin := (s.BreakSeconds + 30) / 60
	strict := s.Strict
	autoStart := s.AutoStart
	autoOn := s.AutoOn
	auto1, auto2 := s.Auto1, s.Auto2

	// Win+L cannot be blocked from a user program: Windows routes it to the
	// lock screen before any hook sees it. Locking is therefore treated as a
	// pause — the break keeps its remaining time and comes back on unlock.
	hint := "休息时屏蔽键鼠 · 锁屏后剩余休息继续"
	if s.GuardFailed != "" {
		hint = "锁定未完全生效：" + s.GuardFailed
	}

	ui.Box(c).Fill().Background(colBg).Children(func() {
		ui.Column(c).Fill().Padding(18).Gap(0).AlignItems(ui.Stretch).Children(func() {
			// Title bar: the window drags by this row.
			ui.Row(c).AlignItems(ui.Center).Gap(8).DragWindow().Children(func() {
				ui.Box(c).Size(7, 7).Radius(3.5).Background(colAccent)
				ui.Text(c, "MyGo · RestGuard").FontSize(12).Bold().TextColor(colText)
				ui.Spacer(c).Grow(1)
				closeButton(c, a.HideWindow)
			})

			ui.Spacer(c).Height(10)

			ui.Column(c).AlignItems(ui.Center).Gap(0).Children(func() {
				ui.Text(c, ringCaption(s)).FontSize(11).TextColor(colMuted)
				ui.Spacer(c).Height(10)
				ui.Box(c).Size(176, 176).Draw(func(p *ui.Painter, r ui.Rect) {
					cx, cy := r.X+r.W/2, r.Y+r.H/2
					ring := colAccent
					if s.Phase == Breaking && s.Left <= 5*time.Second {
						ring = colAmber
					}
					drawRing(p, cx, cy, r.W/2-8, 9, ringFrac(s), ring, colTrack)
					drawCentered(p, cx, cy-14, 34, clock(s.Left), colText)
					drawCentered(p, cx, cy+32, 11, ringSub(s), colMuted)
				})
			})

			ui.Spacer(c).Height(16)

			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, "工作时长").FontSize(12).TextColor(colMuted)
				work = stepper(c, "work", work, config.WorkMinMinutes, config.WorkMaxMinutes, 5, "分钟")
			})

			ui.Spacer(c).Height(8)

			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, "休息时长").FontSize(12).TextColor(colMuted)
				breakMin = stepper(c, "break", breakMin, config.BreakMinMinute, config.BreakMaxMinute, 1, "分钟")
			})

			ui.Spacer(c).Height(14)

			// One line: the switch, and the two times of day it fires at,
			// each typed by hand or left as it is.
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, "自动开启").FontSize(13).TextColor(colText)
					ui.Text(c, "运行时间：早上8:30~晚上18:30").FontSize(10).TextColor(colDim)
				})
				auto1 = timeField(c, "auto1", auto1)
				ui.Text(c, "·").FontSize(11).TextColor(colDim)
				auto2 = timeField(c, "auto2", auto2)
				ui.Switch(c, &autoOn)
			})

			ui.Spacer(c).Height(14)

			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, "严格模式").FontSize(13).TextColor(colText)
					ui.Text(c, hint).FontSize(10).TextColor(colDim)
				})
				ui.Switch(c, &strict)
			})

			ui.Spacer(c).Height(14)

			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, "开机自启").FontSize(13).TextColor(colText)
					ui.Text(c, "登录 Windows 后自动在托盘运行").FontSize(10).TextColor(colDim)
				})
				ui.Switch(c, &autoStart)
			})

			ui.Spacer(c).Height(14)

			// All three actions share one height, so the primary and the pair
			// under it read as a single block of controls.
			label, action := a.mainAction(s.Phase)
			ui.PrimaryButton(c, label).Height(actionHeight).FontSize(14).OnClick(action)

			ui.Spacer(c).Height(8)

			ui.Row(c).Gap(10).Children(func() {
				ui.Button(c, "立即休息").Height(actionHeight).Grow(1).OnClick(a.BeginBreak)
				// Idle has nothing to stop, and the button above already
				// starts the cycle.
				if s.Phase != Idle {
					ui.Button(c, "停止").Height(actionHeight).Grow(1).OnClick(a.Stop)
				}
			})

			ui.Spacer(c).Grow(1)

			ui.Row(c).Children(func() {
				ui.Spacer(c).Grow(1)
				ui.Text(c, footer(s)).FontSize(11).TextColor(colDim)
				ui.Spacer(c).Grow(1)
			})
		})
	})

	// The values the widgets wrote into their copies take effect here, once
	// the frame is built.
	if work != s.WorkMinutes || breakMin*60 != s.BreakSeconds {
		seconds := s.BreakSeconds
		if breakMin != (s.BreakSeconds+30)/60 {
			seconds = breakMin * 60
		}
		a.SetTiming(work, seconds)
	}
	if autoOn != s.AutoOn || auto1 != s.Auto1 || auto2 != s.Auto2 {
		a.SetAutoSchedule(autoOn, auto1, auto2)
	}
	if strict != s.Strict {
		a.SetStrict(strict)
	}
	if autoStart != s.AutoStart {
		a.SetAutoStart(autoStart)
	}
}

// closeButton is the window's only chrome: a round, borderless button whose
// background appears under the pointer. The cross is drawn rather than
// typeset, so it stays centred and sharp at any scale.
func closeButton(c *ui.Context, onClick func()) {
	btn := ui.ButtonBase(c.Key("close")).Size(26, 26).Radius(13).
		Label("收起到托盘").Tooltip("收起到托盘").Cursor(ui.CursorPointer)

	hovered, pressed := btn.Hovered(), btn.Pressed()
	bg, fg := colSurface, colMuted
	switch {
	case pressed:
		bg, fg = colCloseDown, colText
	case hovered:
		bg, fg = colCloseHover, colText
	}

	if btn.Background(bg).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		arm := float32(4.2)
		cross := (&ui.Path{}).
			MoveTo(cx-arm, cy-arm).LineTo(cx+arm, cy+arm).
			MoveTo(cx+arm, cy-arm).LineTo(cx-arm, cy+arm).
			Cap(ui.RoundCap)
		p.StrokePath(cross, 1.5, fg)
	}).Clicked() {
		onClick()
	}
}

// fieldHeight is the height of a stepper. Its buttons are square and as tall
// as the field, so the three parts read as one control.
const (
	fieldHeight = 38
	stepSize    = 32
)

// actionHeight is shared by the row of buttons at the bottom: the primary
// action and the two under it are the same height.
const actionHeight = 40

// stepper is a number field with a step button at each end. It takes the
// width its row gives it. It returns what it holds now, which trails value by
// a frame the moment the user changes it.
func stepper(c *ui.Context, key string, value, lo, hi, step int, unit string) int {
	row := ui.Row(c.Key(key)).Height(fieldHeight).Grow(1).Radius(10).
		Background(colSurface).Padding(2).AlignItems(ui.Center).Gap(0)
	buf := ui.Local(row, "text", func() string { return strconv.Itoa(value) })

	delta, focused := 0, false
	row.Children(func() {
		stepButton(c.Key("dec"), "减少", false, func() { delta = -step })
		ui.Row(c).Grow(1).AlignItems(ui.Center).Gap(5).Children(func() {
			ui.Spacer(c).Grow(1)
			in := ui.TextInput(c, buf).Width(38).Height(stepSize).FontSize(15).
				TextColor(colText).Background(ui.RGBA(0, 0, 0, 0)).
				Border(0, colBorder).Padding(0).TextAlign(ui.Center)
			ui.Text(c, unit).FontSize(11).TextColor(colDim)
			ui.Spacer(c).Grow(1)
			focused = in.Focused()
		})
		stepButton(c.Key("inc"), "增加", true, func() { delta = step })
	})

	border := colBorder
	if focused {
		border = colAccent
	}
	row.Border(1, border)

	// A field left alone shows what the app holds: the box takes a new value
	// only while it has the focus, so a number typed halfway, or one out of
	// range, never reaches the app.
	if !focused && *buf != strconv.Itoa(value) {
		*buf = strconv.Itoa(value)
	}
	cur, ok := fieldValue(*buf, lo, hi)
	if !ok {
		if delta == 0 {
			return value
		}
		cur = value
	}
	cur = clampInt(cur+delta, lo, hi)
	if delta != 0 {
		*buf = strconv.Itoa(cur)
	}
	return cur
}

// stepButton is one end of a stepper: a square button with its sign drawn
// rather than typeset, so it stays centred at any scale.
func stepButton(c *ui.Context, label string, plus bool, onClick func()) {
	btn := ui.ButtonBase(c).Size(stepSize, stepSize).Radius(7).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer)

	hovered, pressed := btn.Hovered(), btn.Pressed()
	bg, fg := ui.RGBA(0, 0, 0, 0), colMuted
	switch {
	case pressed:
		bg, fg = colCloseDown, colText
	case hovered:
		bg, fg = colCloseHover, colText
	}

	if btn.Background(bg).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		arm := float32(5.5)
		glyph := (&ui.Path{}).MoveTo(cx-arm, cy).LineTo(cx+arm, cy)
		if plus {
			glyph = glyph.MoveTo(cx, cy-arm).LineTo(cx, cy+arm)
		}
		p.StrokePath(glyph.Cap(ui.RoundCap), 1.6, fg)
	}).Clicked() {
		onClick()
	}
}

// timeField is a small box holding a time of day, typed as "9:00". Like a
// stepper's field, it takes a new value only while what it shows parses;
// what it shows trails value by a frame the moment it changes.
func timeField(c *ui.Context, key string, minutes int) int {
	row := ui.Row(c.Key(key)).Height(30).Radius(8).
		Background(colSurface).Padding(2).AlignItems(ui.Center)
	buf := ui.Local(row, "text", func() string { return clockText(minutes) })

	focused := false
	row.Children(func() {
		in := ui.TextInput(c, buf).Width(46).Height(26).FontSize(13).
			TextColor(colText).Background(ui.RGBA(0, 0, 0, 0)).
			Border(0, colBorder).Padding(0).TextAlign(ui.Center)
		focused = in.Focused()
	})

	border := colBorder
	if focused {
		border = colAccent
	}
	row.Border(1, border)

	// A field left alone shows what the app holds; one being typed keeps
	// its old value until what was typed parses.
	if !focused && *buf != clockText(minutes) {
		*buf = clockText(minutes)
	}
	if v, ok := parseClock(*buf); ok {
		return v
	}
	return minutes
}

// parseClock reads "9:00" or "09:05" as minutes from midnight.
func parseClock(s string) (int, bool) {
	s = strings.TrimSpace(s)
	hour, min, found := strings.Cut(s, ":")
	if !found {
		return 0, false
	}
	h, err1 := strconv.Atoi(strings.TrimSpace(hour))
	m, err2 := strconv.Atoi(strings.TrimSpace(min))
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// clockText writes minutes from midnight the way the field shows them.
func clockText(m int) string {
	return fmt.Sprintf("%d:%02d", m/60, m%60)
}

// fieldValue reads what a field shows, when it shows a number in range.
func fieldValue(text string, lo, hi int) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < lo || n > hi {
		return 0, false
	}
	return n, true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ringSub is the line under the countdown: what the number counts down to.
func ringSub(s Snapshot) string {
	switch s.Phase {
	case Paused:
		return "已暂停"
	case Breaking:
		return "不能操作电脑"
	default:
		return "休息 " + breakText(s.BreakSeconds)
	}
}

func breakText(seconds int) string {
	if seconds%60 == 0 {
		return fmt.Sprintf("%d 分钟", seconds/60)
	}
	return fmt.Sprintf("%d 分 %d 秒", seconds/60, seconds%60)
}

func (a *App) mainAction(p Phase) (string, func()) {
	switch p {
	case Working:
		return "暂停", a.TogglePause
	case Paused:
		return "继续", a.TogglePause
	case Breaking:
		return "结束休息", func() { a.finishBreak(true) }
	default:
		return "开始专注", a.StartWork
	}
}

func footer(s Snapshot) string {
	mins := int(s.Focus.Minutes())
	return fmt.Sprintf("今日完成 %d 次 · 累计 %d 小时 %d 分", s.Today, mins/60, mins%60)
}
