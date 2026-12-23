package main

import (
	"context"
	"embed"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/internal/index"
)

const (
	desktopWindowWidth   = 1130
	desktopWindowHeight  = 760
	desktopMinWidth      = 980
	desktopMinHeight     = 665
	desktopButtonsWide   = 138 // of the three buttons of a window on Windows
	desktopMuteQueueSize = 4
	desktopShutdownWait  = 3 * time.Second
	desktopPadding       = 32
	desktopTroublePad    = 10
	desktopLightsLeft    = 22 // in line with the icons of the sidebar
	desktopLightsTop     = 16
	desktopWarnFontSize  = 14
	desktopLoadFontSize  = 16
)

//go:embed icons
var logos embed.FS
var icons = map[string]*ui.SVG{}

func desktop() error {
	mygo.App.SetName("Tokenbit")
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	var started atomic.Bool
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { cancel() })
	mygo.App.OnQuit(func() { cancel() })
	mygo.App.WhenReady(func() {
		started.Store(true)
		chooseLanguage()
		mygo.Theme.SetSource(mygo.ThemeDark) // the window has one look, and its buttons and menus go with it
		d := newDesk(dir)
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { d.end() })
		go func() {
			defer close(done)
			d.watch(ctx, dir, home)
		}()
	})
	err = mygo.App.Run()
	cancel()
	if started.Load() {
		select {
		case <-done:
		case <-time.After(desktopShutdownWait):
		}
	}
	return err
}

// desk is what the user sees of the app: the main window and, on macOS, the
// icon in the menu bar, with which the app goes on once the window is closed.
// It runs on the main thread.
type desk struct {
	gate     *screenGate
	failure  *ui.Signal[string]
	navigate chan selection
	mute     chan string
	hidden   chan bool // whether the main window is out of sight
	login    loginItem
	window   *mygo.Window // nil while it is closed
	bar      *menuBar     // nil where the app ends with its window
	deaf     []func()     // each ends one of the listeners below
}

func newDesk(dir string) *desk {
	d := &desk{
		failure:  ui.NewSignal(""),
		navigate: make(chan selection, 1),
		mute:     make(chan string, desktopMuteQueueSize),
		hidden:   make(chan bool, 1),
	}
	d.gate = newScreenGate(func(v selection) { sendLatest(d.navigate, v) })
	if runtime.GOOS == "darwin" {
		d.login = loginItem{on: mygo.App.OpenAtLogin, set: mygo.App.SetOpenAtLogin}
		d.bar, _ = newMenuBar(dir, d.open, d.failure.Get) // without the icon the app ends with its window
	}
	d.deaf = []func(){
		mygo.App.OnSecondInstance(func([]string, string) { d.open() }),
		mygo.App.OnNotificationClick(func(string) { d.open() }),
		mygo.App.OnActivate(func(visible bool) {
			if !visible {
				d.open()
			}
		}),
		mygo.App.OnWindowAllClosed(func() {
			if d.bar == nil {
				mygo.App.Quit()
			}
		}),
	}
	if d.bar != nil && mygo.App.WasOpenedAtLogin() {
		d.leave()
	} else {
		d.open()
	}
	return d
}

// open brings the main window to the front, a new one if it was closed.
func (d *desk) open() {
	if w := d.window; w != nil {
		if w.IsMinimized() {
			w.Restore()
		}
		w.Show()
		w.Focus()
		return
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	room := mygo.Screen.PrimaryDisplay().WorkArea
	d.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "Tokenbit", Width: fit(desktopWindowWidth, room.Width), Height: fit(desktopWindowHeight, room.Height),
		MinWidth: fit(narrowest(runtime.GOOS), room.Width), MinHeight: fit(desktopMinHeight, room.Height), BackgroundColor: "#1f2632",
		TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: pnBand,
		TrafficLightPosition: &mygo.Point{X: desktopLightsLeft, Y: desktopLightsTop},
		Content: ui.View(func() {
			d.gate.mount(func() { renderDesktopContent(d.gate.view, d.failure, d.gate.open, d.silence) })
		}),
	})
	d.window.OnMinimize(func() { sendLatest(d.hidden, true) })
	d.window.OnRestore(func() { sendLatest(d.hidden, false) })
	d.window.OnClosed(d.leave)
	sendLatest(d.hidden, false)
}

// fit is a side of the window on a screen with that much room, which a
// computer without a screen does not have.
func fit(side, room int) int {
	if room <= 0 {
		return side
	}
	return min(side, room)
}

// narrowest is the least width of the window, whose line at the top also
// holds the buttons of the window on Windows.
func narrowest(system string) int {
	if system == "windows" {
		return desktopMinWidth + desktopButtonsWide + pnButtonGap - pnPageSide
	}
	return desktopMinWidth
}

// leave goes on without the main window, and without the icon in the Dock.
func (d *desk) leave() {
	d.window = nil
	d.gate.forget()
	pnTime.shown.Set(false)
	sendLatest(d.hidden, true)
	if d.bar != nil {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
}

// end takes the icon off the menu bar as the app quits.
func (d *desk) end() {
	for _, stop := range d.deaf {
		stop()
	}
	if d.bar != nil {
		d.bar.close()
		d.bar.tray.Destroy()
	}
}

func (d *desk) silence(key string) {
	d.gate.ask()
	sendNonBlocking(d.mute, key)
}

// watch collects and shows usage until ctx ends.
func (d *desk) watch(ctx context.Context, dir, home string) {
	err := runDesktop(ctx, dir, index.Roots(home), desktopChannels{
		navigate: d.navigate, mute: d.mute, visibility: d.hidden, login: d.login,
		show: func(v *screen) {
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					d.gate.arrive(v)
				}
			})
		},
	})
	if err != nil && ctx.Err() == nil {
		mygo.RunOnMain(func() {
			d.failure.Set(say("无法更新本机索引，请检查目录或磁盘空间。", "The local index cannot be updated. Check its folder and the disk space."))
		})
	}
}

func renderDesktopContent(view *ui.Signal[*screen], failure *ui.Signal[string], choose func(selection), silence func(string)) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pnBase)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				if v := view.Get(); v != nil {
					panel(v, choose, silence)
				} else {
					renderWait(failure.Get())
				}
			})
		})
		ui.Dynamic(func() { renderTrouble(failure.Get()) })
	})
}

// renderWait fills the window until there are figures. It moves the window too.
func renderWait(trouble string) {
	ui.Column().DragWindow().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(pnBand), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if trouble == "" {
			ui.Row().Style(s.Align(s.Center), s.Gap(desktopTroublePad)).Children(func() {
				pnMarkWaking()
				pnText(say("正在读取本机用量…", "Reading local usage…"), desktopLoadFontSize, pnSub)
			})
		}
	})
}

// renderTrouble stands at the foot, clear of the buttons of the window.
func renderTrouble(trouble string) {
	if trouble == "" {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Shrink(0), s.Padding(desktopTroublePad, desktopPadding)).Children(func() {
		pnText(trouble, desktopWarnFontSize, pnWarn)
	})
}

func sendLatest[T any](ch chan T, v T) {
	select {
	case <-ch:
	default:
	}
	ch <- v
}

func sendNonBlocking[T any](ch chan T, v T) {
	select {
	case ch <- v:
	default:
	}
}
