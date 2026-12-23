package desktop

import (
	"bytes"
	"errors"
	"image/png"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
)

// openDesk starts what the user sees of the app, on macOS.
func openDesk(t *testing.T, dir string) *desk {
	t.Helper()
	apptest.Reset()
	var d *desk
	onMain(func() { d = newDesk(dir) })
	t.Cleanup(func() {
		onMain(func() {
			d.end()
			if d.window != nil {
				d.window.Close()
			}
		})
	})
	if d.bar == nil {
		t.Skip("the menu bar icon is for macOS")
	}
	return d
}

func onMain(fn func()) {
	done := make(chan struct{})
	mygo.RunOnMain(func() { defer close(done); fn() })
	<-done
}

// eventually waits for what the main thread comes to.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		var now bool
		onMain(func() { now = ok() })
		if now {
			return
		}
	}
	t.Fatal("never came:", what)
}

func TestClosingTheWindowKeepsTheAppInTheMenuBar(t *testing.T) {
	d := openDesk(t, t.TempDir())
	if hidden := <-d.hidden; hidden || mygo.App.ActivationPolicy() != mygo.ActivationPolicyRegular {
		t.Fatal("the app starts with its window")
	}
	first := d.window
	onMain(first.Close)
	eventually(t, "the window is closed", func() bool { return d.window == nil })
	if hidden := <-d.hidden; !hidden || mygo.App.ActivationPolicy() != mygo.ActivationPolicyAccessory {
		t.Fatal("without a window the app goes on out of the Dock")
	}
	onMain(d.open)
	if hidden := <-d.hidden; hidden || d.window == nil || d.window == first || mygo.App.ActivationPolicy() != mygo.ActivationPolicyRegular {
		t.Fatal("the window comes back, and the icon in the Dock")
	}
	again := d.window
	onMain(d.open)
	if d.window != again || len(mygo.Windows()) != 1 {
		t.Fatal("a second window opened")
	}
}

func TestNoticeLeadsToTheWindow(t *testing.T) {
	d := openDesk(t, t.TempDir())
	onMain(d.window.Close)
	eventually(t, "the window is closed", func() bool { return d.window == nil })
	apptest.ClickNotification("a window that may run out")
	eventually(t, "the window opens", func() bool { return d.window != nil })
}

func TestIconOpensAndClosesThePanel(t *testing.T) {
	d := openDesk(t, t.TempDir())
	onMain(d.window.Close)
	eventually(t, "the window is closed", func() bool { return d.window == nil })
	onMain(d.bar.toggle)
	eventually(t, "the panel opens", func() bool { return d.bar.panel != nil })
	onMain(d.bar.toggle)
	eventually(t, "the panel closes", func() bool { return d.bar.panel == nil && len(mygo.Windows()) == 0 })

	// A second click before the figures are read leaves it closed.
	onMain(func() { d.bar.toggle(); d.bar.toggle() })
	time.Sleep(100 * time.Millisecond)
	onMain(func() {
		if d.bar.panel != nil || d.bar.stop != nil {
			t.Error("the panel opened after it was closed")
		}
	})

	onMain(d.bar.toggle)
	eventually(t, "the panel opens again", func() bool { return d.bar.panel != nil })
	onMain(d.bar.leave)
	eventually(t, "the panel gives way to the window", func() bool { return d.bar.panel == nil && d.window != nil })
}

func TestPanelReadsTheIndex(t *testing.T) {
	home := t.TempDir()
	run := startDesktop(t, []index.Root{{Client: "codex", Path: filepath.Join("..", "testdata", "codex")}})
	if readGlance(t.Context(), filepath.Join(home, "missing")) != nil {
		t.Fatal("figures without an index")
	}
	run.until(t, "the logs are read", func(v *pages.Screen) bool { return !v.Checked.IsZero() })
	v := readGlance(t.Context(), run.dir)
	if v == nil || v.Select != (pages.Selection{}) || !v.From.Equal(index.Midnight(v.Now)) {
		t.Fatal("the panel shows today", v)
	}
}

func TestBarIconIsOnlyShade(t *testing.T) {
	data, err := barIcon()
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 36 || b.Dy() != 36 {
		t.Fatal(b)
	}
	for y := range 36 {
		for x := range 36 {
			if r, g, b, _ := img.At(x, y).RGBA(); r|g|b != 0 {
				t.Fatal("macOS tints an icon that is only black", x, y)
			}
		}
	}
	if _, _, _, dim := img.At(8, 8).RGBA(); dim == 0 || dim == 0xffff {
		t.Fatal("the first square is dim", dim)
	}
	if _, _, _, lit := img.At(28, 28).RGBA(); lit != 0xffff {
		t.Fatal("the last square is lit", lit)
	}
}

func TestLoginSwitchReportsWhatTheSystemSays(t *testing.T) {
	on, refuse := false, false
	d := &loop{acts: make(chan func() bool, 1), dir: t.TempDir(), login: loginItem{
		on: func() bool { return on },
		set: func(v bool) error {
			if refuse {
				return errors.New("not allowed")
			}
			on = v
			return nil
		},
	}}
	configured := func() *pages.Screen {
		v := &pages.Screen{Settings: meter.Preferences{}}
		d.configure(v)
		return v
	}
	v := configured()
	if v.AtLogin || v.SetAtLogin == nil {
		t.Fatal("off until it is switched on")
	}
	v.SetAtLogin(true)
	if !(<-d.acts)() {
		t.Fatal("the page shows the result at once")
	}
	if v = configured(); !v.AtLogin || v.Broken != "" {
		t.Fatal("not on", v.Broken)
	}
	refuse = true
	v.SetAtLogin(false)
	(<-d.acts)()
	if v = configured(); !v.AtLogin || v.Broken == "" {
		t.Fatal("a refusal is told")
	}
	d.login = loginItem{}
	if configured().SetAtLogin != nil {
		t.Fatal("no switch where the app cannot start at login")
	}
}
