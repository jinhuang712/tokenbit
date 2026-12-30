package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// openDesk starts what the user sees of the app with its icon in the menu bar,
// which only macOS has.
func openDesk(t *testing.T, dir string) *desk {
	t.Helper()
	d := startDesk(t, dir)
	if d.bar == nil {
		t.Skip("the menu bar icon is for macOS")
	}
	return d
}

// startDesk starts what the user sees of the app, on every system, with no
// window to bring back.
func startDesk(t *testing.T, dir string) *desk {
	t.Helper()
	apptest.Reset()
	places.forget()
	return launchDesk(t, dir)
}

// launchDesk starts it as the next launch does, with the window where it was.
func launchDesk(t *testing.T, dir string) *desk {
	t.Helper()
	var d *desk
	onMain(func() { d = newDesk(dir) })
	t.Cleanup(func() { quitDesk(d) })
	return d
}

// quitDesk ends it as the app does. Its window closes last: where the app ends
// with its window, that would take the app of the tests along.
func quitDesk(d *desk) {
	onMain(func() {
		if d.deaf == nil {
			return // it has ended
		}
		d.end()
		d.deaf = nil
		if d.window != nil {
			d.window.Close()
		}
	})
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

func TestPanelUsesNonActivatingFlyout(t *testing.T) {
	d := openDesk(t, t.TempDir())
	var opts mygo.FlyoutOptions
	onMain(func() { opts = d.bar.flyoutOptions() })
	if opts.Popover {
		t.Fatal("tray popover activates the app on macOS and raises the main window")
	}
	if opts.Tray != d.bar.tray || opts.Placement != mygo.PlacementBottom || !opts.Focusable || !opts.Shadow || !opts.FitContent {
		t.Fatalf("unexpected flyout options: %+v", opts)
	}
	if opts.Gap != glanceGap || opts.CornerRadius != glanceRadius {
		t.Fatalf("gap=%d cornerRadius=%d, want %d and %d", opts.Gap, opts.CornerRadius, glanceGap, glanceRadius)
	}

	// Opening the panel while the main window is minimized must not restore or
	// replace the main window; only leave() brings the main window back.
	onMain(d.window.Minimize)
	eventually(t, "the window is minimized", func() bool { return d.window != nil && d.window.IsMinimized() })
	onMain(d.bar.toggle)
	eventually(t, "the panel opens alongside a minimized window", func() bool { return d.bar.panel != nil })
	onMain(func() {
		if !d.window.IsMinimized() {
			t.Error("opening the menu bar panel restored the minimized main window")
		}
	})
	onMain(d.bar.leave)
	eventually(t, "leave closes the panel and restores the main window", func() bool {
		return d.bar.panel == nil && d.window != nil && !d.window.IsMinimized()
	})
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

// asksOnline is an adapter that marks a file whenever it is asked for a quota.
const asksOnline = `#!/bin/sh
read -r ask
case "$ask" in
*'"op":"quota.active"'*)
	of='"type":"observation","subscription":"pro","as_of":"NOW"'
	used=30; case "$ask" in *'"profile":"q"'*) used=40 ;; esac
	echo "{$of,\"kind\":\"window\",\"pool\":\"main\",\"window_minutes\":300,\"used_percent\":$used}"
	echo "{$of,\"kind\":\"balance\",\"pool\":\"main\",\"currency\":\"USD\",\"remaining\":12.4,\"total_amount\":50}"
	echo "{$of,\"kind\":\"budget\",\"pool\":\"main\",\"currency\":\"CNY\",\"used_amount\":32,\"limit_amount\":100}"
	echo "{$of,\"kind\":\"inventory\",\"pool\":\"main\",\"reset_type\":\"weekly\",\"available\":3}"
	echo '{"type":"done","status":"ok"}' ;;
*)
	echo '{"type":"profile","client":"app","profile":"p"}'
	[ "WHO" ] || echo '{"type":"quota_offer","client":"app","profile":"p","subscription":"pro"}
{"type":"quota_offer","client":"app","profile":"q","subscription":"pro"}'
	for who in WHO; do
		echo '{"type":"quota_offer","client":"app","profile":"p","subscription":"pro","account_ref":"'$who'"}'
	done
	echo '{"type":"done"}' ;;
esac
`

// startScripted starts the app, and adds an adapter that knows these logins. With
// an empty name it knows two profiles, and not who is signed in there.
func startScripted(t *testing.T, accounts ...string) testRun {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the adapter of this test is a script")
	}
	bundle := t.TempDir()
	manifest := `{"protocol":1,"id":"acme","version":"1","name":{"en":"Acme"},"entrypoint":["ask"],"capabilities":["discover","quota.active"],
 "clients":[{"id":"app","name":{"en":"Acme"}}],"subscriptions":[{"id":"pro","name":{"en":"Acme Pro"},"quota_client":"app"}]}`
	script := strings.NewReplacer("NOW", time.Now().UTC().Format(time.RFC3339), "WHO", strings.Join(accounts, " ")).Replace(asksOnline)
	if err := errors.Join(
		os.WriteFile(filepath.Join(bundle, "manifest.json"), []byte(manifest), 0o600),
		os.WriteFile(filepath.Join(bundle, "ask"), []byte(script), 0o700), //nolint:gosec // it has to run
	); err != nil {
		t.Fatal(err)
	}
	run := startDesktop(t, []index.Root{{Client: "claude", Path: t.TempDir()}})
	run.navigate <- pages.Selection{Page: "config"}
	run.until(t, "the page", func(v *pages.Screen) bool { return v.Select.Page == "config" })
	_, added := adapter.AddAdapter(run.dir, bundle, adapter.Copied)
	_, enabled := adapter.EnableAdapter(run.dir, "acme")
	if err := errors.Join(added, enabled); err != nil {
		t.Fatal(err)
	}
	return run
}

// only is the one switch that the page has.
func only(v *pages.Screen) pages.QuotaSwitch {
	if all := pages.QuotaSwitches(v); len(all) == 1 {
		return all[0]
	}
	return pages.QuotaSwitch{}
}

// A switch is for every login of its subscription, whatever number there is.
func TestASwitchReachesEveryAccount(t *testing.T) {
	const accounts = 10
	names := make([]string, accounts)
	for i := range names {
		names[i] = fmt.Sprint("login-", i)
	}
	run := startScripted(t, names...)
	v := run.until(t, "the switch", func(v *pages.Screen) bool { return len(only(v).Actions()) == accounts })
	v.QuotaAction(only(v).Actions()...)
	v = run.until(t, "every check", func(v *pages.Screen) bool { return len(only(v).On) == accounts })
	v.QuotaAction(only(v).Actions()...)
	run.until(t, "the end of every check", func(v *pages.Screen) bool { return len(only(v).On) == 0 })
}

// With the loop at a standstill, everything that is pressed waits for it, however
// often that is.
func TestPressesWaitForTheLoop(t *testing.T) {
	run := startScripted(t, "one", "two")
	v := run.until(t, "the switch", func(v *pages.Screen) bool { return len(only(v).Actions()) == 2 })
	run.quit() // nobody takes anything from now on
	writer, err := index.Open(run.dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close() }()
	d := newLoop(writer, writer, channels{})
	d.settings.dir = run.dir
	page := &pages.Screen{}
	d.settings.apply(page, d.report, d.acts, writer.SwitchQuota)
	on := only(v).Actions()
	off := []index.QuotaAction{{Source: on[0].Source}, {Source: on[1].Source}}
	const times = 40
	for range times {
		page.QuotaAction(on...)
		page.QuotaAction(off...)
	}
	page.QuotaAction(on[1])
	if act := d.acts.pop(); act() {
		t.Error("the page is drawn again before anything has changed")
	}
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	left := 2*times + 1
	_ = writer.ObserveQuota(ctx, nil, nil, nil, func() { // which comes after each press
		if left--; left == 0 {
			stop()
		}
	})
	if on := checksIn(t, writer); left != 0 || len(on) != 1 || on[0].Source != off[1].Source {
		t.Fatalf("%d presses got lost, and %+v are on", left, on)
	}
}

// checksIn are the checks that are on in the index.
func checksIn(t *testing.T, db *index.Store) []quota.State {
	t.Helper()
	r, err := db.Query(context.WithoutCancel(t.Context()), index.Request{Command: "discover", Desktop: true})
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(r.Quota, func(s quota.State) bool { return !s.Enabled })
}

// The page still shows one account when the others are already under way. Its
// switch goes off for all of them, also if the app quits right then.
func TestASwitchGoesOffForAccountsThatNobodySaw(t *testing.T) {
	run := startScripted(t, "one", "two", "three", "four", "five", "six")
	v := run.until(t, "the switch", func(v *pages.Screen) bool { return len(only(v).Actions()) == 6 })
	all := only(v).Actions()
	v.QuotaAction(all[0])
	v = run.until(t, "the first account", func(v *pages.Screen) bool { return len(only(v).On) == 1 })
	v.QuotaAction(all...)
	v.QuotaAction(only(v).Actions()...) // of the page that shows only the first one
	run.quit()
	again := startAgain(t, run.dir, []index.Root{{Client: "claude", Path: t.TempDir()}})
	again.navigate <- pages.Selection{Page: "config"}
	v = again.until(t, "the switch after the start", func(v *pages.Screen) bool { return v.Select.Page == "config" && len(only(v).Actions()) == 6 })
	if one := only(v); len(one.On) != 0 || !one.Actions()[0].Enable {
		t.Fatalf("%d accounts are still on", len(one.On))
	}
	if len(v.Quota) != 6 {
		t.Fatal("the presses before the last one got lost", len(v.Quota))
	}
	for _, state := range v.Quota {
		if state.Enabled || state.Code != "disabled" || !state.Next.IsZero() {
			t.Fatalf("%+v", state)
		}
	}
}

// Two people can be signed in to two profiles, and the adapter names neither. The
// window and the panel show both of their quotas.
func TestBothProfilesWithoutANameAreShown(t *testing.T) {
	run := startScripted(t, "")
	v := run.until(t, "the switch", func(v *pages.Screen) bool { return len(only(v).Actions()) == 2 })
	v.QuotaAction(only(v).Actions()...)
	run.until(t, "both answers", func(v *pages.Screen) bool {
		return len(only(v).On) == 2 && !slices.ContainsFunc(only(v).On, func(s quota.State) bool { return s.Code != "ok" })
	})
	run.navigate <- pages.Selection{}
	v = run.until(t, "the overview", func(v *pages.Screen) bool { return v.Select.Page == "" && len(v.Windows) == 2 })
	overview := func(v *pages.Screen) {
		pages.Content(ui.NewSignal(v), ui.NewSignal(""), func(pages.Selection) {}, func(string) {})
	}
	panel := func(v *pages.Screen) { pages.Glance(v, "", func() {}) }
	for name, c := range map[string]struct {
		screen *pages.Screen
		draw   func(*pages.Screen)
		width  float32
	}{"overview": {v, overview, pages.WindowWidth}, "panel": {readGlance(t.Context(), run.dir), panel, pages.GlanceWidth}} {
		screen := c.screen
		var left []float64
		accounts := map[string]bool{}
		for _, w := range screen.Windows {
			left, accounts[w.Account] = append(left, *w.Remaining), true
		}
		if slices.Sort(left); !slices.Equal(left, []float64{60, 70}) || len(accounts) != 2 || len(screen.Observations) != 6 {
			t.Errorf("%s: %v of %d accounts, with %d other readings", name, left, len(accounts), len(screen.Observations))
		}
		tt := ui.NewTester(func() { c.draw(screen) }, c.width, pages.WindowHeight)
		texts := tt.Texts()
		tt.Close()
		if !slices.Contains(texts, "60") || !slices.Contains(texts, "70") {
			t.Errorf("%s: %q", name, texts)
		}
	}
}

// The switch in Settings is all that has an adapter asked online. What comes back
// shows in the window and in the panel, and ends with the adapter.
func TestThePanelShowsWhatAnAdapterWasAsked(t *testing.T) {
	run := startScripted(t, "me")
	v := run.until(t, "the switch", func(v *pages.Screen) bool { return len(only(v).Actions()) == 1 })
	one := only(v)
	if one.Sub != "ext.acme.pro" || len(one.On) != 0 || !one.Actions()[0].Enable || !slices.Equal(v.Fresh, []string{"ext.acme.pro"}) {
		t.Fatalf("%+v, new are %v", one, v.Fresh)
	}
	if panel := readGlance(t.Context(), run.dir); len(panel.Windows)+len(panel.Observations)+len(panel.Quota) != 0 {
		t.Fatalf("somebody was asked before the owner agreed: %+v", panel.Observations)
	}
	v.QuotaAction(one.Actions()[0])
	v = run.until(t, "the answer", func(v *pages.Screen) bool { return len(only(v).On) == 1 && only(v).On[0].Code == "ok" })
	panel := readGlance(t.Context(), run.dir)
	for _, screen := range []*pages.Screen{v, panel} {
		if len(screen.Windows) != 1 || *screen.Windows[0].Remaining != 70 || len(screen.Observations) != 3 {
			t.Fatalf("%+v %+v", screen.Windows, screen.Observations)
		}
	}
	for i, kind := range []meter.ObservationKind{meter.ObservationBalance, meter.ObservationBudget, meter.ObservationInventory} {
		if o := panel.Observations[i]; o.Kind != kind || o.Stale || o.Origin != "adapter:acme" {
			t.Fatalf("%+v", o)
		}
	}
	if _, err := adapter.DisableAdapter(run.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	run.until(t, "the end of the check", func(v *pages.Screen) bool { return len(only(v).On) == 0 && len(only(v).Actions()) == 0 })
	for _, o := range readGlance(t.Context(), run.dir).Observations {
		if !o.Stale || o.Reason != "adapter_disabled" {
			t.Fatalf("a reading passes for a current one: %+v", o)
		}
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
	d := &loop{acts: newActions(), settings: settings{dir: t.TempDir(), login: loginItem{
		on: func() bool { return on },
		set: func(v bool) error {
			if refuse {
				return errors.New("not allowed")
			}
			on = v
			return nil
		},
	}}}
	configured := func() *pages.Screen {
		v := &pages.Screen{Settings: meter.Preferences{}}
		d.settings.apply(v, d.report, d.acts, d.writer.SwitchQuota)
		return v
	}
	v := configured()
	if v.AtLogin || v.SetAtLogin == nil {
		t.Fatal("off until it is switched on")
	}
	v.SetAtLogin(true)
	if !d.acts.pop()() {
		t.Fatal("the page shows the result at once")
	}
	if v = configured(); !v.AtLogin || v.Broken != "" {
		t.Fatal("not on", v.Broken)
	}
	refuse = true
	v.SetAtLogin(false)
	d.acts.pop()()
	if v = configured(); !v.AtLogin || v.Broken == "" {
		t.Fatal("a refusal is told")
	}
	d.settings.login = loginItem{}
	if configured().SetAtLogin != nil {
		t.Fatal("no switch where the app cannot start at login")
	}
}
