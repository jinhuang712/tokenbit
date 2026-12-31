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
	quotaQueue       = 16
	fastCooldown     = time.Second
	slowCooldown     = 3 * time.Second
	hiddenCooldown   = 10 * time.Second
	queryShare       = 25 // a query may fill a twenty-fifth of the time
	secondsPerMinute = 60
)

type loop struct {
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
	acts          *actions // what the window asks for; true queries at once
	refresh       refresher
	settings      settings
	beside        sync.WaitGroup // what runs beside the loop until it ends
	drawn         *index.Request // what the window shows, nil if that is not of the open page
	started       time.Time
	fresh         []string // what this visit of the configuration page has shown for the first time
	met           []string // what any visit has shown for the first time
	minimized     bool
	sel           pages.Selection
	report        index.Report
	leads         map[string]pages.Destination // of the notices so far, by their IDs
	learn         func(map[string]pages.Destination)
	queried       time.Duration // what the last query took
	cooldownTimer *time.Timer
	cooldown      <-chan time.Time
}

type channels struct {
	navigate   <-chan pages.Selection
	mute       <-chan string
	visibility <-chan bool
	show       func(*pages.Screen)
	learn      func(map[string]pages.Destination) // where each notice leads, by its ID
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
	d.settings.dir = dir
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
		learn:         ch.learn,
		settings:      settings{login: ch.login},
		updated:       make(chan struct{}, 1),
		result:        make(chan error, 1),
		quotaDone:     quotaDone,
		quotaResult:   quotaDone,
		quotaActions:  make(chan index.QuotaAction, quotaQueue),
		acts:          newActions(),
		refresh:       newRefresher(quotaDone),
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
		defer close(d.refresh.observeDone)
		d.result <- d.writer.Observe(run, roots, localReady, d.refresh.observeRefresh, notify)
	}()
	d.beside.Go(func() { d.rest.follow(run, localReady) })
	d.beside.Go(func() { serve(run, d.writer, d.seen) })
	d.beside.Go(func() { _ = d.writer.RunAdapters(run, localReady, notify) }) // without it, only the adapters stand still
	d.beside.Go(func() {
		select {
		case <-run.Done():
		case <-localReady:
			_ = d.writer.Compact(run) // without it, the index only stays larger
		}
	})
	d.refresh.readAll = func(quotaDone <-chan struct{}) { d.beside.Go(func() { d.refresh.readAgain(run, quotaDone) }) }
	go func() {
		defer close(d.quotaDone)
		_ = d.writer.ObserveQuota(run, roots, d.quotaActions, localReady, notify)
	}()
	return func() {
		d.cooldownTimer.Stop()
		stop()
		d.beside.Wait()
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
	quotaOut, quotaNext := d.refresh.nextQuota(d.quotaActions)
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case quotaOut <- quotaNext:
		d.refresh.sentQuota()
		return false, nil
	case <-d.acts.ready:
		d.cooldown = nil // whoever asked waits for the result
		if act := d.acts.pop(); act != nil {
			return act(), nil
		}
		return false, nil
	case <-d.refresh.done:
		d.endRefresh()
		return true, nil
	case <-d.quotaResult:
		d.quotaResult = nil
		d.refresh.failQuotas()
		return true, nil
	case err := <-d.result:
		return false, err
	case minimized := <-d.visibility:
		d.minimized = minimized
		if minimized {
			d.rest.tell(ctx, (*index.Store).Rest)
			d.report, d.drawn = index.Report{}, nil
			debug.FreeOSMemory()
			return false, nil
		}
		d.rest.tell(ctx, (*index.Store).Wake)
		return true, nil
	case sel := <-d.navigate:
		d.open(sel)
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

func (d *loop) open(sel pages.Selection) { d.sel, d.drawn = sel, nil }

// beginRefresh reads the logs and asks for the quotas anew, unless that is
// under way. It runs on the loop in the order the window asked. A quota switch
// that was pressed before it takes effect first, see index.Store.SwitchQuota.
func (d *loop) beginRefresh() bool {
	if !d.refresh.start() {
		return false
	}
	d.cooldown = nil
	if d.minimized || d.drawn == nil {
		return !d.minimized
	}
	d.emitScreen(*d.drawn)
	return false
}

// endRefresh lets the result in.
func (d *loop) endRefresh() {
	d.refresh.finish()
	d.cooldown = nil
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
	}, d.open)
	if err != nil || !ok {
		return err
	}
	d.report = r
	pages.UseCatalog(r.Catalog) // a notice names a subscription, also while no page is drawn
	d.tellLeads()
	if err = notifyCredits(ctx, d.writer, d.report, d.started, q.Now); err != nil {
		return err
	}
	if err = d.notifyWindowAlerts(ctx, q.Now); err != nil {
		return err
	}
	if !d.minimized {
		d.meet()
		d.drawn = &q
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
		postWindowNotification(ctx, d.report, w, now)
	}
	return nil
}

func postWindowNotification(ctx context.Context, r index.Report, w meter.Window, now time.Time) {
	title := pages.SubscriptionName(w.Subscription) + " · " + pages.AccountName(w.Account, r.Aliases) + pages.Say(" 额度可能提前用完", ": quota may run out early")
	body := fmt.Sprintf(pages.Say("预计 %s 用完，%s 重置，期间约有 %d 分钟没有可用额度。", "It may run out %s and resets %s, leaving a gap of about %d min."), pages.QuotaMoment(*w.Exhaust, now), pages.QuotaMoment(w.Reset, now), w.GapSeconds/secondsPerMinute)
	body += creditHint(r, w, now)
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
	v.Refreshing, v.Refresh = d.refresh.active, func() { d.acts.push(d.beginRefresh) }
	if d.refresh.quotaFailed {
		v.Broken = pages.Say("额度查询已暂停，请检查数据目录和磁盘空间，然后重新启动 Tokenbit。", "Quota checks are paused. Check the local storage, then open the app again.")
		v.Notice = v.Broken
	}
	if d.sel.Page == "config" {
		d.settings.apply(v, d.report, d.acts, d.writer.SwitchQuota)
	} else if d.sel.Page == "" && !d.refresh.quotaFailed && len(v.Windows) == 0 && len(v.Observations) == 0 {
		v.GoKeys = pages.GoKeys()
		bindQuota(v, d.acts, d.writer.SwitchQuota)
	}
	if d.show != nil {
		d.show(v)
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
