package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/pages"
)

const (
	zoomFile      = "window_zoom.json"
	zoomFileLimit = 4 << 10
	zoomFilePerm  = 0o600
	zoomNonce     = 8
	zoomRest      = 200 * time.Millisecond // without a move, a window has come to rest
	zoomSlack     = 2                      // points that a window may lose as its size is rounded to pixels
)

// resizeMode says whether settling a zoom may enlarge and move the window.
type resizeMode uint8

const (
	keepSize resizeMode = iota // never enlarge or move the window
	mayGrow                    // enlarge and clamp inside the display if needed
)

// savedZoom is what the zoom file holds. It is apart from the preferences,
// which the command line shares and the index watches.
type savedZoom struct {
	Percent int `json:"zoom_percent"`
}

// readZoom is the zoom the user chose last. A file that is missing, damaged or
// names no step of the zoom stands for the default one.
func readZoom(dir string) int {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return pages.DefaultZoomPercent
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(zoomFile)
	if err != nil || !info.Mode().IsRegular() || info.Size() > zoomFileLimit {
		return pages.DefaultZoomPercent
	}
	data, err := root.ReadFile(zoomFile)
	if err != nil {
		return pages.DefaultZoomPercent
	}
	var saved savedZoom
	if json.Unmarshal(data, &saved) != nil || saved.Percent != pages.NormalizeZoomPercent(saved.Percent) {
		return pages.DefaultZoomPercent
	}
	return saved.Percent
}

// saveZoom replaces the zoom file as a whole. It does not wait until the disk
// has it, since the window waits meanwhile: at worst the zoom is the usual one.
func saveZoom(dir string, percent int) error {
	data, err := json.Marshal(savedZoom{Percent: percent})
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	var nonce [zoomNonce]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	name := ".zoom-" + hex.EncodeToString(nonce[:])
	tmp, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, zoomFilePerm)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(name) }() // it is gone once it was renamed
	_, err = tmp.Write(append(data, '\n'))
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return root.Rename(name, zoomFile)
}

// zoomedWindow is what the zoom needs of a *mygo.Window.
type zoomedWindow interface {
	Bounds() mygo.Rectangle
	ContentSize() (width, height int)
	IsMaximized() bool
	IsFullScreen() bool
	IsMinimized() bool
	SetBounds(r mygo.Rectangle)
	SetMinimumSize(width, height int)
}

// windowZoom zooms the pages of the main window and keeps the window large
// enough for them. What the user asked for stays, while a small display or a
// window that cannot grow shows less of it. It runs on the main thread.
type windowZoom struct {
	dir       string
	system    string
	workArea  func(mygo.Rectangle) mygo.Rectangle // of the display a window is on
	requested int                                 // in percent, as the user asked
	effective int                                 // in percent, as the window shows it
	window    zoomedWindow                        // nil while it is closed
	draw      func(zoom float32)
	note      *zoomNote       // of what the keys did, nil while the window is closed
	later     func(fn func()) // runs fn after zoomRest
	least     mygo.Size       // the smallest size the window was given last
	busy      bool            // resizing the window tells of a resize again
	coming    bool            // the window settles with room to grow before long
}

func newWindowZoom(dir string) *windowZoom {
	return &windowZoom{
		dir: dir, system: runtime.GOOS, workArea: workArea,
		requested: readZoom(dir), effective: pages.DefaultZoomPercent,
		later: func(fn func()) { time.AfterFunc(zoomRest, func() { mygo.RunOnMain(fn) }) },
	}
}

// workArea is the room for windows on the display that holds the most of r.
func workArea(r mygo.Rectangle) mygo.Rectangle {
	if room := mygo.Screen.DisplayMatching(r).WorkArea; room.Width > 0 && room.Height > 0 {
		return room
	}
	return mygo.Screen.PrimaryDisplay().WorkArea
}

// commonRoom is the room that a window has on any of the displays.
func commonRoom(displays []mygo.Display) (room mygo.Size) {
	for _, d := range displays {
		if at := d.WorkArea; at.Width > 0 && at.Height > 0 {
			room = mygo.Size{Width: fit(at.Width, room.Width), Height: fit(at.Height, room.Height)}
		}
	}
	return room
}

// firstLeast is the smallest size of a window that is about to open, which MyGo
// may bring back on any display. The size it had last may be a small one, so a
// large zoom takes its room only later.
func (z *windowZoom) firstLeast() mygo.Size {
	room := commonRoom(mygo.Screen.Displays())
	if room == (mygo.Size{}) {
		at := mygo.Screen.PrimaryDisplay().WorkArea
		room = mygo.Size{Width: at.Width, Height: at.Height}
	}
	return z.leastIn(room)
}

func (z *windowZoom) leastIn(room mygo.Size) mygo.Size {
	width, height := pages.MinWindowSize(z.system, pages.ZoomFactor(min(z.requested, pages.DefaultZoomPercent)))
	return mygo.Size{Width: fit(width, room.Width), Height: fit(height, room.Height)}
}

// mount zooms the view that is being made, the one of window, and has it listen
// to the keys of the zoom. The View menu of macOS sends the same keys. The view
// calls it once, outside what new figures make anew.
func (z *windowZoom) mount(window zoomedWindow) {
	view := ui.Current()
	z.window, z.draw, z.note = window, view.SetZoom, newZoomNote(view)
	z.effective, z.least = pages.DefaultZoomPercent, mygo.Size{}
	for _, key := range []struct {
		mods ui.Modifiers
		key  ui.Key
		run  func()
	}{
		{ui.Cmd, ui.KeyEqual, func() { z.step(1) }},
		{ui.Cmd | ui.Shift, ui.KeyEqual, func() { z.step(1) }}, // where + needs Shift
		{ui.Cmd, ui.KeyMinus, func() { z.step(-1) }},
		{ui.Cmd, ui.Key0, z.reset},
	} {
		ui.Shortcut(key.mods, key.key, key.run)
	}
	// The first frame has its zoom already. The window takes its size after it,
	// since a resize would ask for a frame within this one.
	if !window.IsMinimized() {
		z.show(z.best(z.look(), mayGrow))
	}
	z.coming = true
	view.Post(func() {
		if z.window == window {
			z.coming = false
			z.settle(mayGrow)
		}
	})
}

// unmount forgets the window, which has closed.
func (z *windowZoom) unmount() {
	z.note.clear()
	z.window, z.draw, z.note, z.coming = nil, nil, nil, false
}

// ready reports a window that can be zoomed.
func (z *windowZoom) ready() bool { return z.window != nil && !z.busy && !z.window.IsMinimized() }

// step zooms in or out from what the window shows, and tells how far it went.
func (z *windowZoom) step(dir int) {
	if !z.ready() {
		return
	}
	was := z.effective
	if next := pages.StepZoomPercent(was, dir); next != was {
		z.choose(next)
	}
	z.note.tell(pages.ZoomNotice{Percent: z.effective, Limit: limitOf(dir, was, z.effective)})
}

// reset asks for the usual zoom. It stays asked for where only a smaller one has
// room now.
func (z *windowZoom) reset() {
	if !z.ready() {
		return
	}
	was := z.requested
	z.requested = pages.DefaultZoomPercent
	z.settle(mayGrow)
	z.keep(was)
	z.note.tell(pages.ZoomNotice{Percent: z.effective})
}

// choose takes the zoom the user asks for, unless the pages have no room at it.
// A smaller one only needs less than now.
func (z *windowZoom) choose(percent int) {
	at := z.look()
	if percent > z.effective && !at.fits(z.system, percent, mayGrow) {
		return
	}
	was := z.requested
	z.requested = percent
	z.apply(at, percent, mayGrow)
	z.keep(was)
}

// keep saves the requested zoom if it was another one. The window shows it
// already, and does so for this run even if it cannot be saved.
func (z *windowZoom) keep(was int) {
	if z.requested != was {
		_ = saveZoom(z.dir, z.requested)
	}
}

// settle comes back as near to the requested zoom as the window and its display
// have room for. Only with mayGrow may it resize or move the window, which it
// must not while the user or the system does.
func (z *windowZoom) settle(mode resizeMode) {
	if !z.ready() || mode == keepSize && z.coming {
		return
	}
	at := z.look()
	z.apply(at, z.best(at, mode), mode)
}

// freed settles a window that no longer fills its display. macOS tells so at the
// first step of the way to its size of before, so growth waits until it rests,
// and the steps in between do not zoom or resize it.
func (z *windowZoom) freed() {
	z.settle(keepSize)
	if z.window != nil && !z.coming {
		z.coming = true
		z.whenAtRest()
	}
}

func (z *windowZoom) whenAtRest() {
	window, was := z.window, z.window.Bounds()
	z.later(func() {
		switch {
		case z.window != window: // it has closed
		case window.Bounds() != was:
			z.whenAtRest()
		default:
			z.coming = false
			z.settle(mayGrow)
		}
	})
}

// best is the largest step up to the requested one that fits, or the smallest
// step where none does.
func (z *windowZoom) best(at place, mode resizeMode) int {
	for percent := z.requested; ; {
		if at.fits(z.system, percent, mode) {
			return percent
		}
		next := pages.StepZoomPercent(percent, -1)
		if next == percent {
			return percent
		}
		percent = next
	}
}

func (z *windowZoom) show(percent int) {
	if percent != z.effective {
		z.effective = percent
		z.draw(pages.ZoomFactor(percent))
	}
}

// apply shows a zoom, then gives the window the size it needs if it may grow.
func (z *windowZoom) apply(at place, percent int, mode resizeMode) {
	z.busy = true
	defer func() { z.busy = false }()
	z.show(percent)
	least := at.least(z.system, percent)
	least = mygo.Size{Width: fit(least.Width, at.room.Width), Height: fit(least.Height, at.room.Height)}
	grew := false
	if to := at.grown(least); to != at.bounds {
		if mode == mayGrow {
			z.window.SetBounds(to)
			grew = true
		} else {
			least = mygo.Size{Width: min(least.Width, at.bounds.Width), Height: min(least.Height, at.bounds.Height)}
		}
	}
	if grew && z.window != nil {
		// If the system refused to grow the window, fall back to what fits
		// without asking to grow a second time.
		if after := z.look(); !after.fits(z.system, percent, keepSize) {
			percent = z.best(after, keepSize)
			z.show(percent)
			least = after.least(z.system, percent)
			least = mygo.Size{
				Width:  min(fit(least.Width, after.room.Width), after.bounds.Width),
				Height: min(fit(least.Height, after.room.Height), after.bounds.Height),
			}
		}
	}
	if least != z.least {
		z.least = least
		z.window.SetMinimumSize(least.Width, least.Height)
	}
}

// place is where a window is and what it may take.
type place struct {
	bounds mygo.Rectangle
	frame  mygo.Size      // what the borders of the window add to its content
	room   mygo.Rectangle // empty where there is no display
	filled bool           // maximized or in full screen: the window keeps its size
}

func (z *windowZoom) look() place {
	at := place{bounds: z.window.Bounds(), filled: z.window.IsMaximized() || z.window.IsFullScreen()}
	width, height := z.window.ContentSize()
	at.frame = mygo.Size{Width: max(0, at.bounds.Width-width), Height: max(0, at.bounds.Height-height)}
	at.room = z.workArea(at.bounds)
	return at
}

// least is the smallest window, borders and all, that shows the pages whole.
func (at place) least(system string, percent int) mygo.Size {
	width, height := pages.MinWindowSize(system, pages.ZoomFactor(percent))
	return mygo.Size{Width: width + at.frame.Width, Height: height + at.frame.Height}
}

// fits reports whether the pages have room at a zoom: on the display, and in
// the window as it is unless it may grow.
func (at place) fits(system string, percent int, mode resizeMode) bool {
	least := at.least(system, percent)
	if fit(least.Width, at.room.Width) < least.Width || fit(least.Height, at.room.Height) < least.Height {
		return false
	}
	return mode == mayGrow && !at.filled || least.Width <= at.bounds.Width+zoomSlack && least.Height <= at.bounds.Height+zoomSlack
}

// grown is the window at no less than a size. One that has to grow moves back
// from the edges of the room, and any other stays where the user put it.
func (at place) grown(least mygo.Size) mygo.Rectangle {
	to := at.bounds
	if at.filled || to.Width >= least.Width && to.Height >= least.Height {
		return to
	}
	to.Width, to.Height = max(to.Width, least.Width), max(to.Height, least.Height)
	to.X = inside(to.X, to.Width, at.room.X, at.room.Width)
	to.Y = inside(to.Y, to.Height, at.room.Y, at.room.Height)
	return to
}

// inside moves a side back into a room, its start first where it is too long.
func inside(at, side, start, room int) int {
	if room <= 0 {
		return at
	}
	return max(min(at, start+room-side), start)
}
