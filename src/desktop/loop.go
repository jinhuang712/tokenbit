package desktop

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
)

const (
	quotaQueue       = 8
	actionQueue      = 8
	fastCooldown     = time.Second
	slowCooldown     = 3 * time.Second
	hiddenCooldown   = 10 * time.Second
	queryShare       = 10 // a query may fill a tenth of the time
	secondsPerMinute = 60
)

type loop struct {
	dir           string
	writer        *index.Store
	reader        *index.Store
	rest          rest
	seen          chan job // records what the configuration page has shown
	navigate      <-chan pages.Selection
	mute          <-chan string
	visibility    <-chan bool
	show          func(*pages.Screen)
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
	met           []string // what any visit has shown for the first time
	quotaFailed   bool
	minimized     bool
	sel           pages.Selection
	report        index.Report
	queried       time.Duration // what the last query took
	cooldownTimer *time.Timer
	cooldown      <-chan time.Time
}

type channels struct {
	navigate   <-chan pages.Selection
	mute       <-chan string
	visibility <-chan bool
	show       func(*pages.Screen)
	login      loginItem
}

// loginItem has the app start when the user logs in. It is empty where the app
// cannot.
type loginItem struct {
	on  func() bool
	set func(bool) error
}

func follow(ctx context.Context, dir string, roots []index.Root, ch channels) error {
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
	d := newLoop(writer, reader, ch)
	d.dir = dir
	stopWorkers := d.startWorkers(ctx, roots)
	defer stopWorkers()
	return d.run(ctx)
}

func newLoop(writer, reader *index.Store, ch channels) *loop {
	quotaDone := make(chan struct{})
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	return &loop{
		writer:        writer,
		reader:        reader,
		rest:          newRest(writer, reader),
		seen:          make(chan job, 1),
		navigate:      ch.navigate,
		mute:          ch.mute,
		visibility:    ch.visibility,
		show:          ch.show,
		login:         ch.login,
		updated:       make(chan struct{}, 1),
		result:        make(chan error, 1),
		quotaDone:     quotaDone,
		quotaResult:   quotaDone,
		quotaActions:  make(chan index.QuotaAction, quotaQueue),
		acts:          make(chan func() bool, actionQueue),
		started:       time.Now(),
		cooldownTimer: timer,
	}
}

func (d *loop) startWorkers(ctx context.Context, roots []index.Root) func() {
	run, stop := context.WithCancel(ctx)
	localReady := make(chan struct{})
	notify := func() { sendNonBlocking(d.updated, struct{}{}) }
	go func() {
		defer close(d.result)
		d.result <- d.writer.Observe(run, roots, localReady, nil, notify)
	}()
	var beside sync.WaitGroup
	beside.Go(func() { d.rest.follow(run, localReady) })
	beside.Go(func() { serve(run, d.writer, d.seen) })
	go func() {
		defer close(d.quotaDone)
		_ = d.writer.ObserveQuota(run, roots, d.quotaActions, localReady, notify)
	}()
	return func() {
		d.cooldownTimer.Stop()
		stop()
		beside.Wait()
		<-d.quotaDone
		for err := range d.result {
			_ = err
		}
	}
}

func (d *loop) run(ctx context.Context) error {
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

func (d *loop) stepEvent(ctx context.Context) (bool, error) {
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
			d.rest.tell(ctx, (*index.Store).Rest)
			d.report = index.Report{}
			debug.FreeOSMemory()
			return false, nil
		}
		d.rest.tell(ctx, (*index.Store).Wake)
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

func (d *loop) claimManualMute(ctx context.Context, key string) error {
	for _, w := range d.report.Windows {
		if w.Key == key {
			if _, err := d.writer.Claim(ctx, w, "manual"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *loop) queryAndRender(ctx context.Context) error {
	var q index.Request
	var r index.Report
	var ok bool
	var err error
	untilSettled(ctx, d.navigate, func(run context.Context) {
		began := time.Now()
		q, r, ok, err = d.loadScreenReport(run)
		d.queried = time.Since(began)
	}, func(sel pages.Selection) { d.sel = sel })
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
		d.meet()
		d.emitScreen(q)
	}
	d.cooldownTimer.Stop()
	d.cooldownTimer.Reset(refreshPause(q.Command, d.queried))
	d.cooldown = d.cooldownTimer.C
	return nil
}

func (d *loop) loadScreenReport(ctx context.Context) (index.Request, index.Report, bool, error) {
	q := pages.Request(d.sel, time.Now())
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

func (d *loop) notifyWindowAlerts(ctx context.Context, now time.Time) error {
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

func (d *loop) postWindowNotification(ctx context.Context, w meter.Window, now time.Time) {
	title := pages.SubscriptionName(w.Subscription) + " · " + pages.AccountName(w.Account, d.report.Aliases) + pages.Say(" 额度可能提前用完", ": quota may run out early")
	body := fmt.Sprintf(pages.Say("预计 %s 用完，%s 重置，期间约有 %d 分钟没有可用额度。", "It may run out at %s and resets at %s, which leaves %d min without quota."), w.Exhaust.Local().Format("15:04"), w.Reset.Local().Format("15:04"), w.GapSeconds/secondsPerMinute)
	body += creditHint(d.report, w, now)
	mygo.RunOnMain(func() {
		if ctx.Err() == nil {
			_ = mygo.NewNotification(mygo.NotificationOptions{ID: w.Key, Title: title, Body: body}).Show()
		}
	})
}

// meet keeps the marks of the new subscriptions for as long as the
// configuration page is open, and counts them as seen from then on. The index
// may learn of it much later, since it waits for the write that is under way.
func (d *loop) meet() {
	unmet := slices.DeleteFunc(pages.Unmet(d.report), func(one string) bool { return slices.Contains(d.met, one) })
	if d.sel.Page != "config" {
		d.fresh = unmet
		return
	}
	d.fresh = slices.Compact(slices.Sorted(slices.Values(append(d.fresh, unmet...))))
	d.met = append(d.met, unmet...)
	found := d.report.Found
	sendLatest(d.seen, func(writer *index.Store, ctx context.Context) error { return writer.MarkSeen(ctx, found) })
}

func (d *loop) emitScreen(q index.Request) {
	v := pages.NewScreen(d.sel, d.report, q.Now)
	v.Fresh = slices.Clone(d.fresh)
	if d.quotaFailed {
		v.Broken = pages.Say("额度查询已暂停，请检查数据目录和磁盘空间，然后重新启动 Tokenbit。", "Quota checks are paused. Check the local storage, then open the app again.")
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
func (d *loop) configure(v *pages.Screen) {
	v.Settings, v.GoKeys = d.report.Settings, pages.GoKeys()
	if now, err := meter.ReadPreferences(d.dir); err == nil {
		v.Settings = now
	}
	if d.unsaved != "" {
		v.Broken = d.unsaved
	}
	v.QuotaAction = func(action index.QuotaAction) {
		sendNonBlocking(d.acts, func() bool {
			sendNonBlocking(d.quotaActions, action)
			return false // the query runner reports when it took the change
		})
	}
	v.SaveNotices = func(change func(*meter.Notices)) {
		sendNonBlocking(d.acts, func() bool {
			d.unsaved = ""
			if meter.SaveNotices(d.dir, change) != nil {
				d.unsaved = pages.Say("保存失败，请检查 Tokenbit 的设置文件", "Not saved. Check the settings file of Tokenbit.")
			}
			return true
		})
	}
	if d.login.on == nil {
		return
	}
	v.AtLogin = d.login.on()
	v.SetAtLogin = func(on bool) {
		sendNonBlocking(d.acts, func() bool {
			d.unsaved = ""
			if d.login.set(on) != nil {
				d.unsaved = pages.Say("修改失败，请在系统设置的「登录项」中更改", "Not changed. Change it in System Settings, under Login Items.")
			}
			return true
		})
	}
}

// refreshPause is how long background changes wait after a refresh. Tools at
// work write their logs without a break, so the pause grows with the query and
// a costly page cannot keep the processor busy.
func refreshPause(command string, query time.Duration) time.Duration {
	least := fastCooldown
	switch command {
	case "models", "economics":
		least = slowCooldown
	case "windows": // nobody looks, only the notices need it
		least = hiddenCooldown
	}
	return max(least, query*(queryShare-1))
}

// untilSettled runs the query of the open page. Going to another page
// meanwhile ends it and runs the query of that page.
func untilSettled(ctx context.Context, navigate <-chan pages.Selection, query func(context.Context), turn func(pages.Selection)) {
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
