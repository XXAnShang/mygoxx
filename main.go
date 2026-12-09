package main

import (
	"bytes"
	"flag"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"restguard/internal/app"
	"restguard/internal/config"
)

// testBreak is a development aid: a break of this length starts on its own
// right after launch, so the overlay and the input block can be checked
// without waiting out a work period.
var testBreak = flag.Duration("test-break", 0, "start a break of this length after launch")

// testWork does the same for a work period, so the tally can be watched
// without typing into the window first.
var testWork = flag.Duration("test-work", 0, "start a work period of this length after launch")

func main() {
	flag.Parse()
	cfg := config.Load()

	mygo.App.SetName("RestGuard")
	mygo.App.SetVersion("0.1.0")
	mygo.Theme.SetSource(mygo.ThemeDark)

	// One copy only: a second launch brings the first window up instead.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	a := app.New(cfg)

	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:             "RestGuard",
			Width:             420,
			Height:            684,
			Frameless:         true,
			CornerRadius:      16,
			DisableMaximize:   true,
			DisableResize:     true,
			DisableFullScreen: true,
			BackgroundColor:   "#0F1115",
			Content:           ui.View(a.HomeView),
		})
		a.Attach(w)
		w.Center()
		w.Show()
		w.Focus()

		// The close button hides to the tray; quitting is the menu's job.
		w.OnClose(func(e *mygo.CloseEvent) {
			e.PreventDefault()
			w.Hide()
		})

		menu := mygo.NewMenu([]*mygo.MenuItem{
			{Label: "显示窗口", Click: func(*mygo.MenuItem, *mygo.Window) { a.ShowWindow() }},
			{Label: "开始 / 暂停", Click: func(*mygo.MenuItem, *mygo.Window) { a.TogglePause() }},
			{Label: "立即休息", Click: func(*mygo.MenuItem, *mygo.Window) { a.BeginBreak() }},
			{Type: mygo.MenuItemSeparator},
			{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { a.Quit() }},
		})
		if tray, err := mygo.NewTray(mygo.TrayOptions{
			ID:      "main",
			Icon:    trayIcon(),
			ToolTip: "MyGo · RestGuard",
			Menu:    menu,
		}); err == nil {
			a.SetTray(tray)
			tray.OnClick(func() { a.ShowWindow() })
		}

		mygo.GlobalShortcut.Register("Alt+Shift+R", func() { a.BeginBreak() })
		mygo.GlobalShortcut.Register("Alt+Shift+Space", func() { a.TogglePause() })

		mygo.App.OnSecondInstance(func([]string, string) { a.ShowWindow() })
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.Release() })

		a.Start()

		if *testWork > 0 {
			a.Config().WorkMinutes = int(testWork.Minutes())
			go func() {
				time.Sleep(time.Second)
				a.StartWork()
			}()
		}

		if *testBreak > 0 {
			a.Config().BreakSeconds = int(testBreak.Seconds())
			go func() {
				time.Sleep(time.Second)
				a.BeginBreak()
			}()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// trayIcon draws the tray image: a ring with a gap, like a clock face left
// unfinished, in the app's accent colour.
func trayIcon() []byte {
	const size = 32
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	accent := color.RGBA{R: 0x6F, G: 0xA0, B: 0xFF, A: 0xFF}

	cx, cy := float64(size)/2, float64(size)/2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d := math.Hypot(dx, dy)
			if d < 10.5 || d > 14 {
				continue
			}
			// Leave a gap at the top right, as a quarter-hour mark.
			if dx > 0 && dy < 0 && math.Abs(dx) < d*0.55 {
				continue
			}
			img.Set(x, y, accent)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}
