package index

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// The adapters outside of Tokenbit have a loop of their own, so that a slow or
// broken one never holds up the scan of the logs. It only ever asks them what is
// there, what was used and what quotas lie in files, all of it offline.

const (
	extMaxConcurrent = 2
	extPeriod        = 5 * time.Minute
	extBlindPeriod   = 30 * time.Second // where no change of a file is told
	extDebounce      = 2 * time.Second
	extLookDelay     = 150 * time.Millisecond
	maxExtWatches    = 256
)

type extOpener func(adapter.RegisteredAdapter) extReader

type extDone struct {
	slot   *extSlot
	took   time.Duration
	result extResult
}

type extRunner struct {
	store   *Store
	notify  func()
	open    extOpener
	slots   map[string]*extSlot
	done    chan extDone
	running int
	look    time.Time // when to read the registry and the inbox again
	watch   *fsnotify.Watcher
	inbox   string
	period  time.Duration
}

// RunAdapters keeps the usage of the enabled adapters up to date until ctx ends.
// It begins once ready is closed, so that the first scan of the logs comes first.
func (s *Store) RunAdapters(ctx context.Context, ready <-chan struct{}, notify func()) error {
	return s.runAdapters(ctx, ready, notify, openExec)
}

func (s *Store) runAdapters(ctx context.Context, ready <-chan struct{}, notify func(), open extOpener) error {
	if s == nil || s.lock == nil {
		return sql.ErrTxDone
	}
	if notify == nil {
		notify = func() {}
	}
	if ready != nil {
		select {
		case <-ready:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r := &extRunner{store: s, notify: notify, open: open, slots: map[string]*extSlot{}, done: make(chan extDone, extMaxConcurrent)}
	r.startWatch()
	defer r.stop()
	return r.loop(ctx)
}

func (r *extRunner) startWatch() {
	r.period = extBlindPeriod
	inbox, err := adapter.OpenInbox(r.store.dir)
	if err != nil {
		return
	}
	watch, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	r.watch, r.inbox, r.period = watch, inbox, extPeriod
	r.syncWatches()
}

func (r *extRunner) stop() {
	for _, slot := range r.slots {
		if slot.cancel != nil {
			slot.cancel()
		}
	}
	for ; r.running > 0; r.running-- {
		<-r.done
	}
	if r.watch != nil {
		_ = r.watch.Close()
	}
}

func (r *extRunner) loop(ctx context.Context) error {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for ctx.Err() == nil {
		r.wait(ctx, resetAlarm(timer, r.dispatch(ctx, time.Now())))
	}
	return ctx.Err()
}

// wait sleeps until something happens. Only stop closes the watcher, so that
// its channels are open for as long as anybody waits here.
func (r *extRunner) wait(ctx context.Context, alarm <-chan time.Time) {
	var events <-chan fsnotify.Event
	var faults <-chan error
	if r.watch != nil {
		events, faults = r.watch.Events, r.watch.Errors
	}
	select {
	case <-ctx.Done():
	case <-alarm:
	case ended := <-r.done:
		r.finish(ctx, ended)
	case ev := <-events:
		r.changed(ev, time.Now())
	case _, ok := <-faults:
		if !ok {
			return
		}
		r.lookBy(time.Now().Add(extDebounce)) // some change may have been missed
	}
}

func (r *extRunner) lookBy(at time.Time) {
	if at.Before(r.look) {
		r.look = at
	}
}

// dispatch does what is due, and says when the next thing is.
func (r *extRunner) dispatch(ctx context.Context, now time.Time) time.Time {
	if !r.look.After(now) {
		r.look = now.Add(r.period)
		r.reload(ctx, now)
	}
	wake := r.look
	for _, slot := range r.inTurn() {
		switch {
		case slot.cancel != nil:
		case slot.next.After(now):
			wake = earlier(wake, slot.next)
		case r.running < extMaxConcurrent:
			r.start(ctx, slot)
		}
	}
	return wake
}

// inTurn lists the adapters by who has waited longest.
func (r *extRunner) inTurn() []*extSlot {
	out := make([]*extSlot, 0, len(r.slots))
	for _, slot := range r.slots {
		out = append(out, slot)
	}
	slices.SortFunc(out, func(a, b *extSlot) int {
		if order := a.next.Compare(b.next); order != 0 {
			return order
		}
		return strings.Compare(a.reg.ID, b.reg.ID)
	})
	return out
}

// reload follows the registry and the inbox. While the registry cannot be read
// nobody knows what the owner approved, so that nothing runs.
func (r *extRunner) reload(ctx context.Context, now time.Time) {
	all, err := adapter.LoadRegistry(r.store.dir)
	if err != nil {
		r.keepOnly(nil)
		return
	}
	r.keepOnly(all.Adapters)
	for _, reg := range all.Adapters {
		if reg.Enabled && r.slots[reg.ID] == nil {
			r.slots[reg.ID] = &extSlot{reg: reg, reader: r.open(reg), next: now}
		}
	}
	marked := r.store.markAdapters(ctx, all)
	scans, taken := r.store.takeInbox(ctx, all)
	if errors.Join(marked, taken) != nil {
		r.lookBy(now.Add(extFirstBackoff))
	}
	r.scan(scans, now)
	r.syncWatches()
	r.notify()
}

// scan brings the turns forward that somebody asked for.
func (r *extRunner) scan(ids []string, now time.Time) {
	for _, id := range ids {
		for _, slot := range r.slots {
			if id == "" || id == slot.reg.ID {
				slot.want(now, extAsked)
			}
		}
	}
}

// keepOnly ends the adapters that are off, gone or no longer the same.
func (r *extRunner) keepOnly(list []adapter.RegisteredAdapter) {
	for id, slot := range r.slots {
		same := slices.ContainsFunc(list, func(reg adapter.RegisteredAdapter) bool { return reg.Enabled && reflect.DeepEqual(reg, slot.reg) })
		if same {
			continue
		}
		if slot.cancel != nil {
			slot.cancel()
		}
		delete(r.slots, id)
	}
}

func (r *extRunner) start(ctx context.Context, slot *extSlot) {
	work, cancel := context.WithCancel(ctx)
	slot.cancel = cancel
	rest := slot.resting(time.Now())
	r.running++
	go func() {
		began := time.Now()
		result := r.store.syncAdapter(work, slot.reg, slot.reader, rest)
		r.done <- extDone{slot, time.Since(began), result}
	}()
}

func (r *extRunner) finish(ctx context.Context, ended extDone) {
	r.running--
	ended.slot.cancel()
	if ctx.Err() != nil || r.slots[ended.slot.reg.ID] != ended.slot {
		return // it was turned off meanwhile
	}
	ended.slot.record(time.Now(), ended.took, ended.result)
	r.syncWatches()
	r.notify()
}

// changed follows a change of a file that somebody asked to be told of.
func (r *extRunner) changed(ev fsnotify.Event, now time.Time) {
	if ev.Op == fsnotify.Chmod {
		return
	}
	dir, name := filepath.Dir(ev.Name), filepath.Base(ev.Name)
	switch dir {
	case r.inbox:
		if strings.HasSuffix(name, ".json") && !ev.Has(fsnotify.Remove) {
			r.lookBy(now.Add(extLookDelay))
		}
	case r.store.dir:
		if name == adapter.RegistryFile {
			r.lookBy(now.Add(extLookDelay))
		}
		if name == meter.PreferencesFile {
			r.wantAll(now.Add(extDebounce), func(*extSlot) bool { return true })
		}
	default:
		r.wantAll(now.Add(extDebounce), func(slot *extSlot) bool {
			return slices.Contains(slot.watch, ev.Name) || slices.Contains(slot.watch, dir)
		})
	}
}

func (r *extRunner) wantAll(at time.Time, which func(*extSlot) bool) {
	for _, slot := range r.slots {
		if which(slot) {
			slot.want(at, extChanged)
		}
	}
}

// syncWatches follows the files that the adapters named. One that was replaced
// is watched again after the turn that its change brought.
func (r *extRunner) syncWatches() {
	if r.watch == nil {
		return
	}
	want := r.watched()
	for _, path := range r.watch.WatchList() {
		if want[path] {
			delete(want, path)
		} else {
			_ = r.watch.Remove(path)
		}
	}
	for path := range want {
		_ = r.watch.Add(path)
	}
}

// watched lists the data folder, the inbox and what the adapters named.
func (r *extRunner) watched() map[string]bool {
	out := map[string]bool{r.store.dir: true, r.inbox: true}
	for _, slot := range r.slots {
		for _, path := range slot.watch {
			if len(out) < maxExtWatches {
				out[path] = true
			}
		}
	}
	return out
}
