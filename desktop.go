package main

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"time"

	"github.com/egoist/mygo"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

const (
	desktopQuotaQueue     = 8
	desktopActionQueue    = 8
	desktopFastCooldown   = time.Second
	desktopSlowCooldown   = 3 * time.Second
	desktopHiddenCooldown = 10 * time.Second
	desktopQueryShare     = 10 // a query may fill a tenth of the time
	secondsPerMinute      = 60
)

type desktopLoop struct {
	dir           string
	writer        *index.Store
	reader        *index.Store
	navigate      <-chan selection
	mute          <-chan string
	visibility    <-chan bool
	show          func(*screen)
	updated       chan struct{}
	result        chan error
	quotaDone     chan struct{}
	quotaResult   <-chan struct{}
	quotaActions  chan index.QuotaAction
	acts          chan func() bool // what the window asks for; true queries at once
	started       time.Time
	login         loginItem
	unsaved       string   // what the last change of a setting ran into
	fresh         []string // what this visit of the configuration page has shown for the first time
	quotaFailed   bool
	minimized     bool
	sel           selection
	report        index.Report
	queried       time.Duration // what the last query took
	cooldownTimer *time.Timer
	cooldown      <-chan time.Time
}

type desktopChannels struct {
	navigate   <-chan selection
	mute       <-chan string
	visibility <-chan bool
	show       func(*screen)
	login      loginItem
}

// loginItem has the app start when the user logs in. It is empty where the app
// cannot.
type loginItem struct {
	on  func() bool
	set func(bool) error
}

func runDesktop(ctx context.Context, dir string, roots []index.Root, ch desktopChannels) error {
	writer, err := index.Open(dir, true)
	if err != nil {
		return err
	}
	defer func() { _ = writer.Close() }()
	reader, err := index.Open(dir, false)
	if err != nil {
		return err
	}
	defer func() { _ = reader.Close() }()
	d := newDesktopLoop(writer, reader, ch)
	d.dir = dir
	stopWorkers := d.startWorkers(ctx, roots)
	defer stopWorkers()
	return d.run(ctx)
}

func newDesktopLoop(writer, reader *index.Store, ch desktopChannels) *desktopLoop {
	quotaDone := make(chan struct{})
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	return &desktopLoop{
		writer:        writer,
		reader:        reader,
		navigate:      ch.navigate,
		mute:          ch.mute,
		visibility:    ch.visibility,
		show:          ch.show,
		login:         ch.login,
		updated:       make(chan struct{}, 1),
		result:        make(chan error, 1),
		quotaDone:     quotaDone,
		quotaResult:   quotaDone,
		quotaActions:  make(chan index.QuotaAction, desktopQuotaQueue),
		acts:          make(chan func() bool, desktopActionQueue),
		started:       time.Now(),
		cooldownTimer: timer,
	}
}

func (d *desktopLoop) startWorkers(ctx context.Context, roots []index.Root) func() {
	run, stop := context.WithCancel(ctx)
	localReady := make(chan struct{})
	notify := func() { sendNonBlocking(d.updated, struct{}{}) }
	go func() {
		defer close(d.result)
		d.result <- d.writer.Observe(run, roots, localReady, nil, notify)
	}()
	go func() {
		defer close(d.quotaDone)
		_ = d.writer.ObserveQuota(run, roots, d.quotaActions, localReady, notify)
	}()
	return func() {
		d.cooldownTimer.Stop()
		stop()
		<-d.quotaDone
		for err := range d.result {
			_ = err
		}
	}
}

func (d *desktopLoop) run(ctx context.Context) error {
	for {
		shouldQuery, err := d.stepEvent(ctx)
		if err != nil {
			return err
		}
		if !shouldQuery {
			continue
		}
		if err = d.queryAndRender(ctx); err != nil {
			return err
		}
	}
}

func (d *desktopLoop) stepEvent(ctx context.Context) (bool, error) {
	// Keep one pending background update during bursts of commits. Navigation
	// and window restoration remain immediate even during the first import.
	changes := d.updated
	if d.cooldown != nil {
		changes = nil
	}
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case act := <-d.acts:
		d.cooldown = nil // whoever asked waits for the result
		return act(), nil
	case <-d.quotaResult:
		d.quotaResult = nil
		d.quotaFailed = true
		return true, nil
	case err := <-d.result:
		return false, err
	case minimized := <-d.visibility:
		d.minimized = minimized
		if minimized {
			d.report = index.Report{}
			debug.FreeOSMemory()
			return false, nil
		}
		return true, nil
	case sel := <-d.navigate:
		d.sel = sel
		return true, nil
	case key := <-d.mute:
		return true, d.claimManualMute(ctx, key)
	case <-d.cooldown:
		d.cooldown = nil
		return false, nil
	case <-changes:
		return true, nil
	}
}

func (d *desktopLoop) claimManualMute(ctx context.Context, key string) error {
	for _, w := range d.report.Windows {
		if w.Key == key {
			if _, err := d.writer.Claim(ctx, w, "manual"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *desktopLoop) queryAndRender(ctx context.Context) error {
	var q index.Request
	var r index.Report
	var ok bool
	var err error
	untilSettled(ctx, d.navigate, func(run context.Context) {
		began := time.Now()
		q, r, ok, err = d.loadScreenReport(run)
		d.queried = time.Since(began)
	}, func(sel selection) { d.sel = sel })
	if err != nil || !ok {
		return err
	}
	d.report = r
	if err = notifyCredits(ctx, d.writer, d.report, d.started, q.Now); err != nil {
		return err
	}
	if err = d.notifyWindowAlerts(ctx, q.Now); err != nil {
		return err
	}
	if !d.minimized {
		if err = d.meet(ctx); err != nil {
			return err
		}
		d.emitScreen(q)
	}
	d.cooldownTimer.Stop()
	d.cooldownTimer.Reset(refreshPause(q.Command, d.queried))
	d.cooldown = d.cooldownTimer.C
	return nil
}

func (d *desktopLoop) loadScreenReport(ctx context.Context) (index.Request, index.Report, bool, error) {
	q := screenRequest(d.sel, time.Now())
	if d.minimized {
		q = index.Request{Command: "windows", Now: q.Now}
	}
	r, err := d.reader.Query(ctx, q)
	if errors.Is(err, index.ErrNotIndexed) {
		return q, r, false, nil
	}
	if err != nil {
		return q, r, false, err
	}
	return q, r, true, nil
}

func (d *desktopLoop) notifyWindowAlerts(ctx context.Context, now time.Time) error {
	for i, w := range d.report.Windows {
		if !d.report.Settings.Notices().RunOut || !w.Alert || w.Exhaust == nil || w.AsOf.Before(d.started) || now.Sub(w.AsOf) > time.Minute {
			continue
		}
		ok, err := d.writer.Claim(ctx, w, "alert")
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		d.report.Windows[i].Muted = true
		d.postWindowNotification(ctx, w, now)
	}
	return nil
}

func (d *desktopLoop) postWindowNotification(ctx context.Context, w meter.Window, now time.Time) {
	title := subName(w.Subscription) + " · " + accountName(w.Account, d.report.Aliases) + say(" 额度可能提前用完", ": quota may run out early")
	body := fmt.Sprintf(say("预计 %s 耗尽，%s 重置，可能有 %d 分钟空档。", "It may run out at %s and resets at %s, which leaves %d min without quota."), w.Exhaust.Local().Format("15:04"), w.Reset.Local().Format("15:04"), w.GapSeconds/secondsPerMinute)
	body += creditHint(d.report, w, now)
	mygo.RunOnMain(func() {
		if ctx.Err() == nil {
			_ = mygo.NewNotification(mygo.NotificationOptions{ID: w.Key, Title: title, Body: body}).Show()
		}
	})
}

// meet keeps the marks of the new subscriptions for as long as the
// configuration page is open, and counts them as seen from then on.
func (d *desktopLoop) meet(ctx context.Context) error {
	found := unmet(d.report)
	if d.sel.Page != "config" {
		d.fresh = found
		return nil
	}
	d.fresh = slices.Compact(slices.Sorted(slices.Values(append(d.fresh, found...))))
	return d.writer.MarkSeen(ctx, d.report.Found)
}

func (d *desktopLoop) emitScreen(q index.Request) {
	v := toScreen(d.sel, d.report, q.Now)
	v.Fresh = slices.Clone(d.fresh)
	if d.quotaFailed {
		v.Broken = say("额度查询已暂停，请检查本地存储后重新打开应用。", "Quota checks are paused. Check the local storage, then open the app again.")
		v.Notice = v.Broken
	}
	if d.sel.Page == "config" {
		d.configure(v)
	}
	if d.show != nil {
		d.show(v)
	}
}

// configure gives the configuration page the settings of now, which the index
// only gets with its next scan, and the ways to change them.
func (d *desktopLoop) configure(v *screen) {
	v.Settings, v.GoKeys = d.report.Settings, goKeys()
	if now, err := meter.ReadPreferences(d.dir); err == nil {
		v.Settings = now
	}
	if d.unsaved != "" {
		v.Broken = d.unsaved
	}
	v.quotaAction = func(action index.QuotaAction) {
		sendNonBlocking(d.acts, func() bool {
			sendNonBlocking(d.quotaActions, action)
			return false // the query runner reports when it took the change
		})
	}
	v.saveNotices = func(change func(*meter.Notices)) {
		sendNonBlocking(d.acts, func() bool {
			d.unsaved = ""
			if meter.SaveNotices(d.dir, change) != nil {
				d.unsaved = say("没有保存，请检查 Tokenbit 的设置文件", "Not saved. Check the settings file of Tokenbit.")
			}
			return true
		})
	}
	if d.login.on == nil {
		return
	}
	v.AtLogin = d.login.on()
	v.setAtLogin = func(on bool) {
		sendNonBlocking(d.acts, func() bool {
			d.unsaved = ""
			if d.login.set(on) != nil {
				d.unsaved = say("没有改成，请到系统设置的“登录项”里更改", "Not changed. Change it in System Settings, under Login Items.")
			}
			return true
		})
	}
}

// refreshPause is how long background changes wait after a refresh. Tools at
// work write their logs without a break, so the pause grows with the query and
// a costly page cannot keep the processor busy.
func refreshPause(command string, query time.Duration) time.Duration {
	least := desktopFastCooldown
	switch command {
	case "models", "economics":
		least = desktopSlowCooldown
	case "windows": // nobody looks, only the notices need it
		least = desktopHiddenCooldown
	}
	return max(least, query*(desktopQueryShare-1))
}

func screenRequest(v selection, now time.Time) index.Request {
	if v.Page == "economics" {
		// It shows every subscription, whichever one is picked.
		return index.Request{Command: "economics", Inferred: true, Cycle: v.Cycle, Desktop: true, Now: now}
	}
	from, until := selectionTimeRange(v, now)
	cmd := selectionCommand(v.Page)
	f := index.Filter{
		From: &from, Until: &until, Subscription: v.Subscription,
		Inferred: v.Subscription != "", // also what only the client points to
	}
	if cmd == "models" {
		until = until.Truncate(time.Millisecond)
		f.Group = "model"
	}
	if pnIsOverview(v.Page) && v.Subscription != "" {
		f.Group = "model" // the models of one subscription come with its totals
	}
	return index.Request{
		Speeds:        v.View == viewSpeed,
		BillingPeriod: v.Period == periodMonth && (cmd == "" || cmd == "models"),
		Cycle:         v.Back,
		Command:       cmd, Filter: f, Desktop: true, Now: now,
	}
}

func selectionTimeRange(v selection, now time.Time) (time.Time, time.Time) {
	if v.Page == "report" {
		return weekRange(now, v.Week)
	}
	at := v.at(now)
	return at.from, at.until
}

func selectionCommand(page string) string {
	if page == "config" {
		return "discover"
	}
	return page
}

// untilSettled runs the query of the open page. Going to another page
// meanwhile ends it and runs the query of that page.
func untilSettled(ctx context.Context, navigate <-chan selection, query func(context.Context), turn func(selection)) {
	for {
		run, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			query(run)
		}()
		select {
		case <-done:
			stop()
			return
		case sel := <-navigate:
			stop()
			<-done
			turn(sel)
		}
	}
}
