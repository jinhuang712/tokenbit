package desktop

import (
	"maps"
	"testing"
	"time"

	"github.com/egoist/mygo/apptest"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
	"github.com/jinhuang712/tokenbit/src/quota"
)

var weekOfOne = pages.Destination{Subscription: "chatgpt", Account: "one", Pool: "codex", Minutes: 10080}

func noticeWindow(key string, minutes int64) meter.Window {
	sample := meter.Sample{Client: "codex", Subscription: "chatgpt", Account: "one", Pool: "codex", Minutes: minutes}
	return meter.Window{Key: key, Sample: sample}
}

func TestANoticeLeadsToWhatItIsAbout(t *testing.T) {
	alert, sent, calm := noticeWindow("alert", 300), noticeWindow("sent", 10080), noticeWindow("calm", 60)
	alert.Alert, sent.Muted = true, true
	expiry := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	of := func(account string) quota.Source {
		return quota.Source{Client: "codex", Subscription: "chatgpt", Account: account}
	}
	got := noticeLeads(index.Report{
		Windows: []meter.Window{alert, sent, calm},
		Quota:   []quota.State{{Source: of("one")}, {Source: of("two"), Inventory: &quota.Inventory{Expiries: []time.Time{expiry}}}},
	})
	want := map[string]pages.Destination{
		"alert": {Subscription: "chatgpt", Account: "one", Pool: "codex", Minutes: 300}, "sent": weekOfOne,
		creditKey("two", expiry): {Subscription: "chatgpt", Account: "two"},
	}
	if !maps.Equal(got, want) {
		t.Errorf("%+v, not %+v", got, want)
	}
}

// The ID under which a notice is sent is the one that is looked up.
func TestTheNoticeOfACreditLeadsToItsAccount(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	r := multiProfileCreditExpiryFixture(now)
	writer := openCreditTestStore(t, t.TempDir())
	t.Cleanup(func() { _ = writer.Close() })
	leads, sent := noticeLeads(r), map[string]bool{}
	post := func(id, _, _ string) { sent[leads[id].Account] = leads[id].Subscription == "chatgpt" }
	if err := claimCreditAlerts(t.Context(), writer, r, creditAlertWindow{started: now, now: now}, post); err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{meter.Hash("personal"): true, meter.Hash("work"): true}; !maps.Equal(sent, want) {
		t.Errorf("the notices lead to %v, not to %v", sent, want)
	}
}

// A notice can be clicked after its window has started again. The main thread
// has a map of its own.
func TestEarlierNoticesStillLeadSomewhere(t *testing.T) {
	var told []map[string]pages.Destination
	d := newLoop(nil, nil, channels{learn: func(leads map[string]pages.Destination) { told = append(told, leads) }})
	d.tellLeads()
	if len(told) != 1 || len(told[0]) != 0 {
		t.Fatal("the first figures are not told of", told)
	}
	for _, key := range []string{"before the reset", "after the reset", "after the reset"} {
		w := noticeWindow(key, 10080)
		w.Alert = true
		d.report = index.Report{Windows: []meter.Window{w}}
		d.tellLeads()
	}
	if len(told) != 3 || len(told[1]) != 1 || len(told[2]) != 2 || told[2]["before the reset"] != weekOfOne {
		t.Fatalf("%+v", told)
	}
	clear(told[2])
	if len(d.leads) != 2 {
		t.Error("the threads share a map")
	}
}

// goesTo takes the page that the window asked for last.
func (d *desk) goesTo(t *testing.T, what string, want pages.Selection) {
	t.Helper()
	select {
	case got := <-d.navigate:
		if got != want {
			t.Errorf("%s leads to %+v, not to %+v", what, got, want)
		}
	default:
		t.Errorf("%s leads nowhere", what)
	}
}

func TestAClickOnANoticeOpensItsSubscription(t *testing.T) {
	d := openDesk(t, t.TempDir())
	filtered := pages.Selection{Page: "models", Subscription: "claude"}
	marked := func() (at pages.Arrival) {
		onMain(func() { at = pages.Led(weekOfOne.Selection()) })
		return at
	}
	onMain(func() { d.learn(map[string]pages.Destination{"known": weekOfOne}) })
	for what, hide := range map[string]func(){
		"a window in front": func() {}, "a minimized window": func() { d.window.Minimize() },
		"a hidden window": func() { d.window.Hide() }, "a closed window": func() { d.window.Close() },
	} {
		onMain(func() { d.choose(filtered) })
		d.goesTo(t, "the sidebar", filtered)
		onMain(hide)
		eventually(t, what, func() bool { return what != "a closed window" || d.window == nil })
		apptest.ClickNotification("known")
		eventually(t, what+" comes back", func() bool { return d.window != nil && d.window.IsVisible() && !d.window.IsMinimized() })
		d.goesTo(t, "a notice with "+what, weekOfOne.Selection())
		if at := marked(); at.Destination != weekOfOne {
			t.Errorf("with %s the notice marks %+v", what, at)
		}
	}
	onMain(func() { d.choose(filtered) })
	d.goesTo(t, "the sidebar", filtered)
	if at := marked(); at.Destination != (pages.Destination{}) {
		t.Errorf("%+v stays marked as the user goes on", at)
	}
	apptest.ClickNotification("unknown")
	d.goesTo(t, "an unknown notice", pages.Selection{})
	onMain(func() { d.lead(weekOfOne); d.window.Close() })
	eventually(t, "the window is closed", func() bool { return d.window == nil })
	if at := marked(); at.Destination != (pages.Destination{}) {
		t.Errorf("%+v stays marked in the next window", at)
	}
}

// A click before the first figures leads to the overview, and on from there once
// they are known, unless the user has gone somewhere meanwhile.
func TestANoticeWaitsForTheFirstFigures(t *testing.T) {
	leads := map[string]pages.Destination{"known": weekOfOne}
	for what, c := range map[string]struct {
		meanwhile func(d *desk)
		want      pages.Selection
	}{
		"waits":           {func(*desk) {}, weekOfOne.Selection()},
		"goes on":         {func(d *desk) { d.choose(pages.Selection{Page: "report"}) }, pages.Selection{Page: "report"}},
		"closes a window": {func(d *desk) { d.window.Close() }, pages.Selection{}},
	} {
		d := openDesk(t, t.TempDir())
		apptest.ClickNotification("known")
		onMain(func() { c.meanwhile(d) })
		eventually(t, what, func() bool { return what != "closes a window" || d.window == nil })
		onMain(func() { d.learn(leads) })
		d.goesTo(t, "a user that "+what, c.want)
		onMain(func() {
			if d.awaited != "" || what == "closes a window" && d.window != nil {
				t.Errorf("a user that %s is taken by surprise", what)
			}
		})
		quitDesk(d)
	}
}

// A click on a row closes the panel and opens the window at it. The foot opens
// the window as it was.
func TestARowOfThePanelOpensTheWindow(t *testing.T) {
	d := openDesk(t, t.TempDir())
	now, share := time.Now(), 40.
	v := &pages.Screen{Now: now, Windows: []pages.Allowance{{
		Client: "codex", Subscription: "chatgpt", Account: "one", Pool: "codex", Length: "7d", Minutes: 10080,
		Remaining: &share, AsOf: now.Add(-time.Minute), Reset: now.Add(48 * time.Hour),
	}}}
	click := func(name string) {
		t.Helper()
		onMain(d.window.Minimize)
		onMain(d.bar.toggle)
		eventually(t, "the panel opens", func() bool { return d.bar.panel != nil })
		onMain(func() {
			d.bar.view.Set(v)
			panel := ui.NewTester(d.bar.draw, pages.GlanceWidth, 300)
			defer panel.Close()
			if err := panel.Click(name); err != nil {
				t.Error(err, panel.Texts())
			}
		})
		eventually(t, "the panel gives way to the window", func() bool { return d.bar.panel == nil && !d.window.IsMinimized() })
	}
	click(pages.Say("打开", "Open"))
	if len(d.navigate) != 0 {
		t.Error("the foot leads to another page", <-d.navigate)
	}
	click("40")
	d.goesTo(t, "a row", weekOfOne.Selection())
	onMain(func() {
		if at := pages.Led(weekOfOne.Selection()); !at.HasWindow(v.Windows[0]) {
			t.Errorf("the row marks %+v", at)
		}
	})
}
