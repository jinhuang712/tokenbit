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
	windowKey    = "main" // under which MyGo remembers the place of the window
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
	// The click that launched the app can arrive before the desk exists.
	var opening string
	stop := mygo.App.OnNotificationClick(func(id string) { opening = id })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { cancel() })
	mygo.App.OnQuit(func() { cancel() })
	mygo.App.WhenReady(func() {
		started.Store(true)
		pages.ChooseLanguage()
		mygo.Theme.SetSource(mygo.ThemeDark) // the window has one look, and its buttons and menus go with it
		stop()
		d := newDesk(dir)
		if opening != "" {
			d.answer(opening)
		}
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
	sight    *sight    // which tells of it
	login    loginItem
	zoom     *windowZoom
	order    *pages.AccountOrder          // of the window and of the panel
	window   *mygo.Window                 // nil while it is closed
	bar      *menuBar                     // nil where the app ends with its window
	leads    map[string]pages.Destination // of the notices by their IDs, nil until the first figures
	awaited  string                       // a notice that was clicked before those
	deaf     []func()                     // each ends one of the listeners below
}

func newDesk(dir string) *desk {
	d := &desk{
		failure:  ui.NewSignal(""),
		navigate: make(chan pages.Selection, 1),
		mute:     make(chan string, muteQueue),
		hidden:   make(chan bool, 1),
		zoom:     newWindowZoom(dir),
		order:    newAccountOrder(dir),
	}
	d.sight = newSight(func(away bool) { sendLatest(d.hidden, away) })
	d.gate = pages.NewGate(func(v pages.Selection) { sendLatest(d.navigate, v) })
	if runtime.GOOS == "darwin" {
		d.login = loginItem{on: mygo.App.OpenAtLogin, set: mygo.App.SetOpenAtLogin}
		d.bar, _ = newMenuBar(dir, pages.GlanceWays{Open: d.open, Lead: d.lead}, d.failure.Get, d.order) // without the icon the app ends with its window
	}
	d.deaf = []func(){
		mygo.App.OnSecondInstance(func([]string, string) { d.open() }),
		mygo.App.OnNotificationClick(d.answer),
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
		mygo.Screen.OnDisplaysChanged(func() { d.zoom.settle(keepSize) }),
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
	least := d.zoom.firstLeast()
	d.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "Tokenbit", Width: fit(pages.WindowWidth, room.Width), Height: fit(pages.WindowHeight, room.Height),
		MinWidth: least.Width, MinHeight: least.Height, StateKey: windowKey, BackgroundColor: "#1f2632",
		TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: pages.Band,
		TrafficLightPosition: &mygo.Point{X: pages.LightsLeft, Y: pages.LightsTop},
		Content:              ui.View(d.view),
	})
	d.window.OnMinimize(func() { d.sight.set(true) })
	d.window.OnRestore(func() {
		d.sight.set(false)
		d.zoom.settle(mayGrow)
	})
	d.window.OnUnmaximize(d.zoom.freed)
	d.window.OnLeaveFullScreen(d.zoom.freed)
	d.window.OnResize(func() { d.zoom.settle(keepSize) })
	d.window.OnMove(func() { d.zoom.settle(keepSize) }) // maybe to a smaller display
	d.window.OnClosed(d.leave)
	d.sight.set(false)
}

// lead brings the main window to an account or to one of its windows, or to the
// whole overview.
func (d *desk) lead(to pages.Destination) {
	d.awaited = ""
	d.gate.Lead(to) // first, so that the window does not come up with another page
	d.open()
}

// answer goes where a notice leads. An ID that nothing is known of leads to the
// overview, for now where there are no figures yet.
func (d *desk) answer(id string) {
	d.lead(d.leads[id])
	if d.leads == nil {
		d.awaited = id
	}
}

// learn takes in where the notices lead.
func (d *desk) learn(leads map[string]pages.Destination) {
	d.leads = leads
	if to, ok := leads[d.awaited]; ok && d.window != nil {
		d.gate.Lead(to)
	}
	d.awaited = ""
}

// choose goes to a page that the user picks in the window.
func (d *desk) choose(sel pages.Selection) {
	d.awaited = ""
	d.gate.Unlead()
	d.gate.Open(sel)
}

// view fills the main window. MyGo runs it once for each window, after open has
// it, and figures that arrive later only make anew what is inside the gate.
func (d *desk) view() {
	d.zoom.mount(d.window)
	d.sight.mount(d.gate.View.Get)
	note := d.zoom.note.notice
	d.gate.Mount(func() {
		pages.ContentWindow(pages.Window{
			View: d.gate.View, Failure: d.failure, Choose: d.choose, Silence: d.silence,
			Order: d.order, Over: []func(){func() { pages.ZoomHUD(note) }},
		})
	})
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
	d.zoom.unmount()
	d.gate.Forget()
	d.gate.Unlead()
	d.sight.set(true)
	if d.bar != nil {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
}

// end takes the icon off the menu bar as the app quits.
func (d *desk) end() {
	d.zoom.unmount()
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
		learn: func(leads map[string]pages.Destination) {
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					d.learn(leads)
				}
			})
		},
	})
	if err != nil && ctx.Err() == nil {
		mygo.RunOnMain(func() {
			d.gate.Fail()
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
