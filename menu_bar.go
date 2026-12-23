package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/internal/index"
)

const (
	glancePause = 10 * time.Second // between two readings while the panel is open
	glanceRetry = time.Second      // until there is something to show
)

// menuBar is the icon in the menu bar and the panel under it. The app goes on
// without a window as long as it is there. It runs on the main thread.
type menuBar struct {
	tray    *mygo.Tray
	dir     string
	open    func() // brings the main window
	trouble func() string
	view    *ui.Signal[*screen]
	panel   *mygo.Window // nil while it is closed
	stop    func()       // ends the reading for the panel, nil while there is none
}

func newMenuBar(dir string, open func(), trouble func() string) (*menuBar, error) {
	icon, err := barIcon()
	if err != nil {
		return nil, err
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "tokenbit", Icon: icon, IconIsTemplate: true, ToolTip: "Tokenbit"})
	if err != nil {
		return nil, err
	}
	b := &menuBar{tray: tray, dir: dir, open: open, trouble: trouble, view: ui.NewSignal[*screen](nil)}
	tray.SetAccessibilityLabel("Tokenbit")
	tray.OnClick(b.toggle)
	tray.OnRightClick(b.menu)
	return b, nil
}

// toggle reads the figures first and opens the panel with them, so that it
// opens at its size. The reading takes about 40 ms.
func (b *menuBar) toggle() {
	if b.stop != nil {
		b.close()
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	b.stop = stop
	go followGlance(ctx, b.dir, func(v *screen) {
		mygo.RunOnMain(func() {
			if ctx.Err() == nil {
				b.show(v)
			}
		})
	})
}

func (b *menuBar) show(v *screen) {
	b.view.Set(v)
	if b.panel != nil {
		return
	}
	panel := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray: b.tray, Placement: mygo.PlacementBottom, Popover: true, Focusable: true, Shadow: true,
		Width: glanceWidth, Height: glanceEmpty + glanceFoot, FitContent: true, BackgroundColor: "#1f2632",
		Content: ui.View(func() {
			ui.Dynamic(func() { glance(b.view.Get(), b.trouble(), b.leave) })
		}),
	})
	b.panel = panel
	panel.OnClosed(func() {
		if b.panel == panel { // and not one that was opened since
			b.closed()
		}
	})
}

// leave goes from the panel to the main window.
func (b *menuBar) leave() {
	b.close()
	b.open()
}

func (b *menuBar) close() {
	if b.panel != nil {
		b.panel.Close()
	}
	b.closed()
}

func (b *menuBar) closed() {
	if b.stop != nil {
		b.stop()
	}
	b.stop, b.panel = nil, nil
}

// menu shows the menu of a right click. The icon has it only that long, since
// an icon with a menu shows it on every click.
func (b *menuBar) menu() {
	b.close()
	b.tray.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Label: say("打开 Tokenbit", "Open Tokenbit"), Click: func(*mygo.MenuItem, *mygo.Window) { b.open() }},
		mygo.Separator(),
		{Label: say("退出 Tokenbit", "Quit Tokenbit"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	}))
	defer b.tray.SetMenu(nil)
	b.tray.PopUpMenu()
}

// followGlance reads the figures of the panel until ctx ends. It shows nil
// while there is no index to read.
func followGlance(ctx context.Context, dir string, show func(*screen)) {
	for {
		v, pause := readGlance(ctx, dir), glancePause
		if v == nil {
			pause = glanceRetry
		}
		show(v)
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

func readGlance(ctx context.Context, dir string) *screen {
	store, err := index.Open(dir, false)
	if err != nil {
		return nil
	}
	defer func() { _ = store.Close() }()
	today, now := selection{}, time.Now()
	r, err := store.Query(ctx, screenRequest(today, now))
	if err != nil {
		return nil
	}
	return toScreen(today, r, now)
}

// The icon in pixels, two for a point.
const (
	barSize   = 36
	barEdge   = 4
	barSquare = 8
	barPitch  = 10
	barCorner = .79 // what a rounded corner covers of its pixel
)

// barIcon draws the logo for the menu bar, which tints it: nine squares that
// light toward the lower right.
func barIcon() ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, barSize, barSize))
	for i, light := range pnMarkLight {
		for at := range barSquare * barSquare {
			x, y := at%barSquare, at/barSquare
			a := light
			if x%(barSquare-1) == 0 && y%(barSquare-1) == 0 {
				a *= barCorner
			}
			img.SetNRGBA(barEdge+i%3*barPitch+x, barEdge+i/3*barPitch+y, color.NRGBA{A: uint8(a * math.MaxUint8)})
		}
	}
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}
