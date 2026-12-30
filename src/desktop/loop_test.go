package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
	"github.com/jinhuang712/tokenbit/src/quota"
)

type testRun struct {
	ctx      context.Context
	dir      string
	frames   chan *pages.Screen
	navigate chan pages.Selection
	quit     func() // and wait until everything has ended
}

func startDesktop(t *testing.T, roots []index.Root) testRun {
	t.Helper()
	return startAgain(t, t.TempDir(), roots)
}

// startAgain starts the app with what an earlier run has left in a folder.
func startAgain(t *testing.T, dir string, roots []index.Root) testRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	run := testRun{ctx: ctx, dir: dir, frames: make(chan *pages.Screen), navigate: make(chan pages.Selection, 1)}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		defer close(run.frames)
		done <- follow(ctx, run.dir, roots, channels{
			navigate: run.navigate,
			show: func(v *pages.Screen) {
				select {
				case run.frames <- v:
				case <-ctx.Done():
				}
			},
		})
	}()
	run.quit = func() {
		cancel()
		for err := range done {
			_ = err
		}
	}
	t.Cleanup(run.quit)
	return run
}

// until waits for a screen that is as it should be.
func (run testRun) until(t *testing.T, what string, ok func(*pages.Screen) bool) *pages.Screen {
	t.Helper()
	for {
		select {
		case v := <-run.frames:
			if v == nil {
				t.Fatal("desktop stopped unexpectedly")
			}
			if ok(v) {
				return v
			}
		case <-run.ctx.Done():
			t.Fatal("never came: " + what)
		}
	}
}

func TestConfigurationTakesEffect(t *testing.T) {
	// The relay of Claude Code is a local file, so nothing goes online.
	run := startDesktop(t, []index.Root{{Client: "claude", Path: t.TempDir()}})
	run.navigate <- pages.Selection{Page: "config"}
	v := run.until(t, "the page", func(v *pages.Screen) bool { return v.Select.Page == "config" && len(v.Profiles) == 1 })
	if v.Settings.Notices() != (meter.Notices{RunOut: true, Credits: true}) {
		t.Fatal(v.Settings)
	}
	v.SaveNotices(func(n *meter.Notices) { n.RunOut = false })
	v = run.until(t, "the notice", func(v *pages.Screen) bool { return !v.Settings.Notices().RunOut })
	if !v.Settings.Notices().Credits {
		t.Fatal("the other notice changed too")
	}
	if len(pages.QuotaSwitches(v)) != 0 {
		t.Fatal("a folder without usage is not a subscription", v.Found)
	}
	if err := meter.SaveBilling(run.dir, "claude", "", 15, nil); err != nil {
		t.Fatal(err)
	}
	claude := func(v *pages.Screen) pages.QuotaSwitch {
		for _, one := range pages.QuotaSwitches(v) {
			if one.Sub == "claude" {
				return one
			}
		}
		return pages.QuotaSwitch{}
	}
	v = run.until(t, "the subscription that was recorded", func(v *pages.Screen) bool { return claude(v).Sub != "" })
	if len(claude(v).On) != 0 {
		t.Fatal("finding a subscription switched its check on")
	}
	if !slices.Equal(v.Fresh, []string{"claude"}) {
		t.Fatal("a new subscription has no mark", v.Fresh)
	}
	run.navigate <- pages.Selection{}
	run.until(t, "the overview without a mark", func(v *pages.Screen) bool { return v.Select.Page == "" && len(v.Fresh) == 0 })
	run.navigate <- pages.Selection{Page: "config"}
	v = run.until(t, "the page again", func(v *pages.Screen) bool { return v.Select.Page == "config" })
	if len(v.Fresh) != 0 {
		t.Fatal("a subscription is new only once", v.Fresh)
	}
	for _, action := range claude(v).Actions() {
		v.QuotaAction(action)
	}
	v = run.until(t, "the query", func(v *pages.Screen) bool { return len(claude(v).On) == 1 && claude(v).On[0].Code == "relay_missing" })
	for _, action := range claude(v).Actions() {
		v.QuotaAction(action)
	}
	v = run.until(t, "the end of the query", func(v *pages.Screen) bool { return len(claude(v).On) == 0 })
	if err := os.WriteFile(filepath.Join(run.dir, meter.PreferencesFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	v.SaveNotices(func(n *meter.Notices) { n.RunOut = true })
	run.until(t, "the failure", func(v *pages.Screen) bool { return v.Broken != "" && !v.Settings.Notices().RunOut })
}

// An adapter that is added while the app runs shows up in Settings by itself,
// and nobody is asked for its quota.
func TestAnAdapterArrivesByItself(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the adapter of this test is a script")
	}
	bundle := t.TempDir()
	root, err := os.OpenRoot(bundle)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for name, text := range map[string]string{
		"manifest.json": `{"protocol":1,"id":"acme","version":"1","name":{"en":"Acme"},"entrypoint":["adapter"],"capabilities":["discover","quota.active"],
 "clients":[{"id":"app","name":{"en":"Acme"}}],"subscriptions":[{"id":"pro","name":{"en":"Acme Pro"},"quota_client":"app"}]}`,
		"adapter": "#!/bin/sh\necho '{\"type\":\"profile\",\"client\":\"app\",\"profile\":\"p\"}\n{\"type\":\"subscription_hint\",\"client\":\"app\",\"subscription\":\"pro\"}\n{\"type\":\"done\"}'\n",
	} {
		if err := root.WriteFile(name, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	run := startDesktop(t, []index.Root{{Client: "claude", Path: t.TempDir()}})
	run.navigate <- pages.Selection{Page: "config"}
	run.until(t, "the page", func(v *pages.Screen) bool { return v.Select.Page == "config" })
	if _, err := adapter.AddAdapter(run.dir, bundle, adapter.Copied); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.EnableAdapter(run.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	v := run.until(t, "the subscription", func(v *pages.Screen) bool { return len(pages.QuotaSwitches(v)) == 1 })
	one := pages.QuotaSwitches(v)[0]
	if one.Sub != "ext.acme.pro" || len(one.On) != 0 || len(one.Actions()) != 0 {
		t.Fatalf("%+v", one)
	}
	if !slices.ContainsFunc(v.Profiles, func(s index.Source) bool { return s.Client == "ext.acme.app" && s.Status == "ready" }) {
		t.Fatalf("%+v", v.Profiles)
	}
}

func TestClaudeHistoryArrivesByItself(t *testing.T) {
	root := t.TempDir()
	data := fmt.Sprintf(`{"version":2,"samples":[{"t":%d,"org":"00000000-0000-4444-8888-222222222222","u":{"fh":20}}]}`, time.Now().UnixMilli())
	if err := os.WriteFile(filepath.Join(root, "plan-usage-history.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	run := startDesktop(t, []index.Root{{Client: "claude-desktop", Path: root}})
	run.until(t, "the reading", func(v *pages.Screen) bool {
		return slices.ContainsFunc(v.Windows, func(a pages.Allowance) bool { return a.Remaining != nil && *a.Remaining == 80 && !a.Stale })
	})
}

func TestGoingToAnotherPageEndsTheQuery(t *testing.T) {
	navigate := make(chan pages.Selection, 1)
	page := "slow"
	var ran []string
	untilSettled(t.Context(), navigate, func(ctx context.Context) {
		ran = append(ran, page)
		if page == "slow" {
			navigate <- pages.Selection{Page: "report"}
			<-ctx.Done() // it only ends when it is told to
		}
	}, func(sel pages.Selection) { page = sel.Page })
	if len(ran) != 2 || ran[1] != "report" {
		t.Fatal(ran)
	}
}

func TestRefreshPauseGrowsWithTheQuery(t *testing.T) {
	for _, tc := range []struct {
		command     string
		query, want time.Duration
	}{
		{"report", 30 * time.Millisecond, fastCooldown},
		{"report", 340 * time.Millisecond, 8160 * time.Millisecond},
		{"economics", 100 * time.Millisecond, slowCooldown},
		{"economics", time.Second, 24 * time.Second},
		{"windows", 12 * time.Millisecond, hiddenCooldown},
	} {
		if got := refreshPause(tc.command, tc.query); got != tc.want {
			t.Errorf("%s after %v waits %v", tc.command, tc.query, got)
		}
	}
}

// The history of Claude Desktop is a file that nothing watches, so within the
// time of this test only a refresh finds a new one.
func TestARefreshReadsTheLogsAnew(t *testing.T) {
	root := t.TempDir()
	run := startDesktop(t, []index.Root{{Client: "claude-desktop", Path: root}})
	known := func(v *pages.Screen) bool {
		return slices.ContainsFunc(v.Windows, func(a pages.Allowance) bool { return a.Remaining != nil && *a.Remaining == 80 })
	}
	run.navigate <- pages.Selection{Page: "config"}
	v := run.until(t, "the first reading of the logs", func(v *pages.Screen) bool { return v.Select.Page == "config" && len(v.Profiles) == 1 })
	for _, sel := range []pages.Selection{{Page: "report"}, {Page: "models"}, {Page: "economics"}, {}} {
		if v.Refresh == nil || v.Refreshing {
			t.Fatalf("%q cannot refresh, or does so by itself", v.Select.Page)
		}
		run.navigate <- sel
		v = run.until(t, "the page", func(v *pages.Screen) bool { return v.Select == sel })
	}
	if known(v) {
		t.Fatal("there is a reading already")
	}
	data := fmt.Sprintf(`{"version":2,"samples":[{"t":%d,"org":"00000000-0000-4444-8888-222222222222","u":{"fh":20}}]}`, time.Now().UnixMilli())
	if err := os.WriteFile(filepath.Join(root, "plan-usage-history.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 3 { // an eager click asks once
		v.Refresh()
	}
	run.until(t, "the begin", func(v *pages.Screen) bool { return v.Refreshing })
	v = run.until(t, "the end", func(v *pages.Screen) bool { return !v.Refreshing })
	if !known(v) {
		t.Fatal("it ended without what is new", v.Windows)
	}
	v.Refresh()
	run.until(t, "the next begin", func(v *pages.Screen) bool { return v.Refreshing })
	run.until(t, "the next end", func(v *pages.Screen) bool { return !v.Refreshing })
}

// refreshLoop is a loop whose logs and quotas the test reads itself.
type refreshLoop struct {
	*loop
	shown []*pages.Screen
}

func newRefreshLoop(t *testing.T) (*refreshLoop, context.CancelFunc) {
	t.Helper()
	dir := t.TempDir()
	writer, err := index.Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := index.Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = reader.Close(), writer.Close() })
	d := &refreshLoop{}
	d.loop = newLoop(writer, reader, channels{show: func(v *pages.Screen) { d.shown = append(d.shown, v) }})
	d.settings.dir, d.drawn = dir, &index.Request{Now: time.Now()}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	d.refresh.readAll = func(quotaDone <-chan struct{}) { d.beside.Go(func() { d.refresh.readAgain(ctx, quotaDone) }) }
	d.emitScreen(*d.drawn)
	return d, cancel
}

// step has the loop take what comes next.
func (d *refreshLoop) step(t *testing.T) bool {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
	defer stop()
	query, err := d.stepEvent(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return query
}

func (d *refreshLoop) last() *pages.Screen { return d.shown[len(d.shown)-1] }

// over fails if what runs beside the loop does not end.
func (d *refreshLoop) over(t *testing.T) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); d.beside.Wait() }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the refresh hangs")
	}
}

func TestARefreshWaitsForTheLogsAndTheQuotas(t *testing.T) {
	d, _ := newRefreshLoop(t)
	d.cooldown = make(chan time.Time)
	d.last().Refresh()
	if d.step(t) || len(d.shown) != 2 || !d.last().Refreshing || d.cooldown != nil {
		t.Fatal("the window does not tell of it at once", len(d.shown))
	}
	if d.step(t) {
		t.Fatal("sending the quota refresh queried")
	}
	logs, quotas := <-d.refresh.observeRefresh, <-d.quotaActions
	if !quotas.Refresh || quotas.Done == nil {
		t.Fatal("the quotas are not asked anew", quotas)
	}
	d.last().Refresh()
	if d.step(t) || len(d.shown) != 2 {
		t.Fatal("a second click counts while it runs")
	}
	close(logs)
	time.Sleep(20 * time.Millisecond)
	if len(d.refresh.done) != 0 {
		t.Fatal("it ended before the quotas answered")
	}
	close(quotas.Done)
	d.over(t)
	d.cooldown = make(chan time.Time)
	if !d.step(t) || d.refresh.active || d.cooldown != nil {
		t.Fatal("new figures wait at its end")
	}
	d.last().Refresh()
	if d.step(t) || !d.refresh.active {
		t.Fatal("it cannot be asked for again")
	}
	d.step(t)
	close(<-d.refresh.observeRefresh)
	close((<-d.quotaActions).Done)
	d.over(t)
}

// Turning a quota check off and clicking Refresh right away has the check end
// before the refresh asks for anything. The refresh still comes to its end.
func TestDisableBeforeRefreshKeepsOrder(t *testing.T) {
	d, _ := newRefreshLoop(t)
	d.sel = pages.Selection{Page: "config"}
	d.emitScreen(*d.drawn)
	v := d.last()
	src := quota.Source{Client: "claude", Subscription: "claude", Account: "claude-default", Profile: "default"}
	v.QuotaAction(index.QuotaAction{Source: src, Enable: true})
	v.QuotaAction(index.QuotaAction{Source: src, Enable: false})
	v.Refresh()
	for range 4 { // three queued actions from d.acts and the delivery to d.quotaActions
		if d.step(t) {
			t.Fatal("unexpected immediate query")
		}
	}
	if len(d.quotaActions) != 1 {
		t.Fatal("the switches wait in the queue of the refresh", len(d.quotaActions))
	}
	ctx, stop := context.WithCancel(t.Context())
	var workers sync.WaitGroup
	read := make(chan struct{})
	workers.Go(func() { _ = d.writer.Observe(ctx, nil, read, d.refresh.observeRefresh, nil) })
	workers.Go(func() { _ = d.writer.ObserveQuota(ctx, nil, d.quotaActions, read, nil) })
	d.over(t)
	stop()
	workers.Wait()
	r, err := d.writer.Query(t.Context(), index.Request{Command: "discover", Desktop: true})
	if err != nil || len(r.Quota) != 1 || r.Quota[0].Enabled || r.Quota[0].Code != "disabled" || !r.Quota[0].LastAttempt.IsZero() {
		t.Fatalf("the refresh came before the switch: %+v %v", r.Quota, err)
	}
}

// A full quota channel retains Refresh in FIFO order until capacity opens,
// and waits for its acknowledgment before finishing.
func TestFullQuotaQueueRetainsRefresh(t *testing.T) {
	d, _ := newRefreshLoop(t)
	for range quotaQueue {
		d.quotaActions <- index.QuotaAction{}
	}
	d.last().Refresh()
	if d.step(t) || !d.refresh.active {
		t.Fatal("refresh did not start when quota channel was full")
	}
	close(<-d.refresh.observeRefresh)
	time.Sleep(20 * time.Millisecond)
	if len(d.refresh.done) != 0 {
		t.Fatal("refresh finished before the queued quota refresh was accepted")
	}
	for range quotaQueue {
		<-d.quotaActions
	}
	if d.step(t) {
		t.Fatal("delivering the queued refresh queried")
	}
	got := <-d.quotaActions
	if !got.Refresh || got.Done == nil {
		t.Fatalf("queued refresh was dropped or corrupted: %+v", got)
	}
	close(got.Done)
	d.over(t)
	if !d.step(t) || d.refresh.active {
		t.Fatal("refresh did not finish after quota acknowledgment")
	}
}

// A burst of window actions retains Refresh in FIFO order and delivers both
// the local scan and the quota refresh once drained.
func TestBurstOfActionsRetainsRefresh(t *testing.T) {
	d, _ := newRefreshLoop(t)
	ran := 0
	for range 24 {
		d.acts.push(func() bool { ran++; return false })
	}
	d.last().Refresh()
	for range 26 { // 24 actions + beginRefresh + deliver quota refresh
		if d.step(t) {
			t.Fatal("unexpected query while draining actions")
		}
	}
	if ran != 24 || !d.refresh.active {
		t.Fatalf("ran %d actions, active=%v", ran, d.refresh.active)
	}
	logs, quotas := <-d.refresh.observeRefresh, <-d.quotaActions
	if !quotas.Refresh || quotas.Done == nil {
		t.Fatalf("queued refresh missing quota action: %+v", quotas)
	}
	close(logs)
	close(quotas.Done)
	d.over(t)
	if !d.step(t) || d.refresh.active {
		t.Fatal("refresh did not finish after burst")
	}
}

func TestARefreshGoesOnWithoutQuotasThatFailed(t *testing.T) {
	d, _ := newRefreshLoop(t)
	d.refresh.failQuotas()
	d.last().Refresh()
	d.step(t)
	close(<-d.refresh.observeRefresh)
	if !d.step(t) || d.refresh.active || len(d.quotaActions) != 0 {
		t.Fatal("it asks for quotas that nobody reads")
	}
}

// A page whose figures are not there yet has none to show, so it is queried.
func TestARefreshOnTheWayToAPageQueriesIt(t *testing.T) {
	d, _ := newRefreshLoop(t)
	d.open(pages.Selection{Page: "models"})
	d.last().Refresh()
	if !d.step(t) || !d.refresh.active || len(d.shown) != 1 {
		t.Fatal("it shows the figures of another page")
	}
}

// Whoever reads for a refresh may end before it takes the job, or before it is
// done with it.
func TestARefreshDoesNotOutliveItsWorkers(t *testing.T) {
	for name, end := range map[string]func(*refreshLoop, context.CancelFunc){
		"the workers are gone": func(d *refreshLoop, _ context.CancelFunc) { close(d.refresh.observeDone); close(d.quotaDone) },
		"they go meanwhile": func(d *refreshLoop, _ context.CancelFunc) {
			d.step(t) // deliver quota refresh to d.quotaActions
			<-d.refresh.observeRefresh
			<-d.quotaActions
			close(d.refresh.observeDone)
			close(d.quotaDone)
		},
		"the app ends": func(_ *refreshLoop, cancel context.CancelFunc) { cancel() },
		"the app ends meanwhile": func(d *refreshLoop, cancel context.CancelFunc) {
			d.step(t)
			<-d.refresh.observeRefresh
			<-d.quotaActions
			cancel()
		},
		"no room for the quotas": func(_ *refreshLoop, cancel context.CancelFunc) { cancel() },
	} {
		t.Run(name, func(t *testing.T) {
			d, cancel := newRefreshLoop(t)
			if name == "no room for the quotas" {
				for range quotaQueue {
					d.quotaActions <- index.QuotaAction{}
				}
			}
			d.last().Refresh()
			d.step(t)
			end(d, cancel)
			d.over(t)
		})
	}
}

// The app quits while its own workers are busy with a refresh.
func TestQuittingEndsARefresh(t *testing.T) {
	d, _ := newRefreshLoop(t)
	ctx, quit := context.WithCancel(t.Context())
	defer quit()
	stopWorkers := d.startWorkers(ctx, []index.Root{{Client: "claude", Path: t.TempDir()}})
	d.last().Refresh() // while the logs are read for the first time
	d.show = func(v *pages.Screen) {
		if v.Refreshing {
			quit()
		}
	}
	done := make(chan error, 1)
	go func() {
		err := d.run(ctx)
		stopWorkers()
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the app does not quit")
	}
}
