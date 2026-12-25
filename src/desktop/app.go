// Package desktop runs the window and the item in the menu bar. It reads the
// logs in the background and hands the figures to the pages.
package desktop

import (
	"context"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/pages"
)

const (
	muteQueue    = 4
	shutdownWait = 3 * time.Second
)

// Run shows Tokenbit until the user quits it.
func Run() error {
	mygo.App.SetName("Tokenbit")
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	dir, err := index.Folder()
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
		pages.ChooseLanguage()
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
		case <-time.After(shutdownWait):
		}
	}
	return err
}

// desk is what the user sees of the app: the main window and, on macOS, the
// icon in the menu bar, with which the app goes on once the window is closed.
// It runs on the main thread.
type desk struct {
	gate     *pages.Gate
	failure  *ui.Signal[string]
	navigate chan pages.Selection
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
		navigate: make(chan pages.Selection, 1),
		mute:     make(chan string, muteQueue),
		hidden:   make(chan bool, 1),
	}
	d.gate = pages.NewGate(func(v pages.Selection) { sendLatest(d.navigate, v) })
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
		Title: "Tokenbit", Width: fit(pages.WindowWidth, room.Width), Height: fit(pages.WindowHeight, room.Height),
		MinWidth: fit(pages.Narrowest(runtime.GOOS), room.Width), MinHeight: fit(pages.MinHeight, room.Height), BackgroundColor: "#1f2632",
		TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: pages.Band,
		TrafficLightPosition: &mygo.Point{X: pages.LightsLeft, Y: pages.LightsTop},
		Content: ui.View(func() {
			d.gate.Mount(func() { pages.Content(d.gate.View, d.failure, d.gate.Open, d.silence) })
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

// leave goes on without the main window, and without the icon in the Dock.
func (d *desk) leave() {
	d.window = nil
	d.gate.Forget()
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
	d.gate.Ask()
	sendNonBlocking(d.mute, key)
}

// watch collects and shows usage until ctx ends.
func (d *desk) watch(ctx context.Context, dir, home string) {
	err := follow(ctx, dir, index.Roots(home), channels{
		navigate: d.navigate, mute: d.mute, visibility: d.hidden, login: d.login,
		show: func(v *pages.Screen) {
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					d.gate.Arrive(v)
				}
			})
		},
	})
	if err != nil && ctx.Err() == nil {
		mygo.RunOnMain(func() {
			d.failure.Set(pages.Say("无法更新本地索引，请检查数据目录和磁盘空间。", "The local index cannot be updated. Check its folder and the disk space."))
		})
	}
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
