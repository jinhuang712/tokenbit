package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/jinhuang712/tokenbit/src/meter"
)

type scanner struct {
	store     *Store
	states    map[string]stream
	prefs     meter.Preferences
	status    Status
	used      uses
	failed    map[string]map[string]string
	refused   map[string]stream // what a file was like when its batch was invalid
	decode    decoder           // readChange, unless a test reads something else
	hot       []file
	subagents map[string][]file // of Claude Code, by the key of their parent
	watchDirs []string
	reload    bool
	notify    func()
	last      time.Time
}

// decoder reads what a file has gained since it was read before.
type decoder func(ctx context.Context, v file, prev stream, parents func(string) map[string]bool) (*change, error)

func (a *scanner) scan(roots []Root) []file {
	a.reloadPreferences()
	previous := a.previousSuccessTimes()
	profiles, err := loadProfiles(a.store.dir, roots)
	a.status.ProfilesError = err != nil
	a.status.Sources = nil
	a.hot = nil
	a.subagents = map[string][]file{}
	a.watchDirs = nil
	a.failed = map[string]map[string]string{}
	seen := map[string]bool{}
	var queue []file
	for _, root := range profiles {
		src, queued := a.scanProfile(root, seen, previous)
		a.status.Sources = append(a.status.Sources, src)
		queue = append(queue, queued...)
	}
	a.countMissingStreams(seen)
	sortRecentFiles(a.hot)
	sortRecentFiles(queue)
	return append(slices.Clone(a.hot), queue...)
}

func (a *scanner) reloadPreferences() {
	p, err := meter.ReadPreferences(a.store.dir)
	a.status.SettingsError = err != nil
	if err == nil {
		a.reload = !reflect.DeepEqual(a.prefs, p)
		a.prefs = p
	}
}

func (a *scanner) previousSuccessTimes() map[string]time.Time {
	previous := make(map[string]time.Time, len(a.status.Sources))
	for _, v := range a.status.Sources {
		key := v.Profile
		if key == "" {
			key = v.Client
		}
		previous[key] = v.LastSuccess
	}
	return previous
}

func (a *scanner) scanProfile(root profileRoot, seen map[string]bool, previous map[string]time.Time) (Source, []file) {
	s := Source{Client: root.Client, Profile: root.id, ProfileName: root.name, ExtraProfile: root.extra, Status: "disabled"}
	a.failed[root.id] = map[string]string{}
	var queued []file
	disabled := slices.Contains(a.prefs.Disabled, root.Client) || root.Client == "claude-desktop" && slices.Contains(a.prefs.Disabled, "claude")
	if !a.status.SettingsError && !disabled {
		var files []file
		files, s = inventory(root)
		queued = a.registerProfileFiles(root, &s, files, seen)
	}
	s.LastSuccess = previous[root.id]
	if s.LastSuccess.IsZero() && !root.extra {
		s.LastSuccess = previous[root.Client]
	}
	return s, queued
}

func (a *scanner) registerProfileFiles(root profileRoot, s *Source, files []file, seen map[string]bool) []file {
	cfg, bad := configured(root)
	s.Configured = cfg
	if bad {
		a.failed[root.id]["config"] = "config_unreadable"
	}
	if s.Failed > 0 {
		a.failed[root.id]["directory"] = "directory_unreadable"
	}
	for _, f := range files {
		seen[f.key] = true
		if f.parent != nil {
			a.subagents[f.parent.key] = append(a.subagents[f.parent.key], f)
		}
	}
	n := min(len(files), 6)
	a.hot = append(a.hot, files[:n]...)
	s.Pending = len(files)
	if root.Client != "claude-desktop" && meter.BuiltInClient(root.Client) {
		a.watchDirs = append(a.watchDirs, root.Path)
		a.watchDirs = append(a.watchDirs, sourceDirs(root.Root)...)
	}
	return files[n:]
}

// countMissingStreams counts the logs that were read once and are gone. What an
// adapter reads is no file that this scan could see.
func (a *scanner) countMissingStreams(seen map[string]bool) {
	for key, st := range a.states {
		if seen[key] || meter.ValidExtClient(st.Client) {
			continue
		}
		a.markMissingStream(st)
	}
}

func (a *scanner) markMissingStream(st stream) {
	for i, s := range a.status.Sources {
		if s.Status == "disabled" {
			continue
		}
		if s.Profile == st.Profile || st.Profile == "" && s.Client == st.Client && !s.ExtraProfile {
			a.status.Sources[i].Missing++
		}
	}
}

func (a *scanner) update(ctx context.Context, files []file, full bool) error {
	mode := scanHot
	if full {
		mode = scanFull
	}
	return a.runUpdate(ctx, files, mode)
}

// sortRecentFiles leaves the subagents of Claude Code for last, since they
// start with the route of their parent.
func sortRecentFiles(files []file) {
	slices.SortStableFunc(files, func(a, b file) int {
		if a.subagent != b.subagent {
			if b.subagent {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.modified, a.modified)
	})
}

type observer struct {
	store     *Store
	roots     []Root
	scanner   scanner
	refresh   <-chan chan struct{}
	watch     *fsnotify.Watcher
	events    <-chan fsnotify.Event
	faults    <-chan error
	wakeTimer *time.Timer
	wake      <-chan time.Time
	full      bool
}

// Observe closes each refresh request channel after the full scan commits.
func (s *Store) Observe(ctx context.Context, roots []Root, ready chan<- struct{}, refresh <-chan chan struct{}, notify func()) error {
	if s == nil || s.lock == nil {
		return sql.ErrTxDone
	}
	if notify == nil {
		notify = func() {}
	}
	a, err := s.loadScanner(ctx, notify)
	if err != nil {
		return err
	}
	if len(a.states) > 0 {
		notify()
	}
	o := &observer{store: s, roots: roots, scanner: a, refresh: refresh}
	o.initWatcher()
	if o.watch != nil {
		defer func() { _ = o.watch.Close() }()
	}
	if err = o.rescan(ctx); err != nil {
		return err
	}
	if ready != nil {
		close(ready)
	}
	return o.run(ctx)
}

func (s *Store) loadScanner(ctx context.Context, notify func()) (scanner, error) {
	states, err := s.load(ctx)
	if err != nil {
		return scanner{}, err
	}
	a := scanner{store: s, states: states, notify: notify}
	var prefs, status []byte
	if err = s.db.QueryRowContext(ctx, "SELECT settings,status FROM observation").Scan(&prefs, &status); err != nil {
		return scanner{}, err
	}
	if err = json.Unmarshal(prefs, &a.prefs); err != nil {
		return scanner{}, err
	}
	if err = json.Unmarshal(status, &a.status); err != nil {
		return scanner{}, err
	}
	a.used, err = s.loadUses(ctx, a.status.Used)
	return a, err
}

func (o *observer) initWatcher() {
	watch, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	o.watch = watch
	o.events = watch.Events
	o.faults = watch.Errors
}

func (o *observer) rescan(ctx context.Context) error {
	files := o.scanner.scan(o.roots)
	o.syncWatchDirs()
	return o.scanner.runUpdate(ctx, files, scanFull)
}

func (o *observer) syncWatchDirs() {
	if o.watch == nil {
		return
	}
	dirs := map[string]bool{o.store.dir: true}
	for _, dir := range o.scanner.watchDirs {
		dirs[dir] = true
	}
	for _, v := range o.scanner.hot {
		if v.client != "claude-desktop" {
			dirs[filepath.Dir(v.path)] = true
		}
	}
	for _, d := range o.watch.WatchList() {
		if dirs[d] {
			delete(dirs, d)
		} else {
			_ = o.watch.Remove(d)
		}
	}
	for d := range dirs {
		_ = o.watch.Add(d)
	}
}

func (o *observer) run(ctx context.Context) error {
	hot := time.NewTicker(900 * time.Millisecond)
	defer hot.Stop()
	all := time.NewTicker(20 * time.Second)
	defer all.Stop()
	o.wakeTimer = time.NewTimer(time.Hour)
	o.wakeTimer.Stop()
	defer o.wakeTimer.Stop()
	for {
		if err := o.step(ctx, hot.C, all.C); err != nil {
			return err
		}
	}
}

func (o *observer) step(ctx context.Context, hotC, allC <-chan time.Time) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-allC:
		return o.rescan(ctx)
	case complete, ok := <-o.refresh:
		if !ok {
			o.refresh = nil
			return nil
		}
		return o.handleRefresh(ctx, complete)
	case <-hotC:
		return o.scanner.runUpdate(ctx, o.scanner.hot, scanHot)
	case _, ok := <-o.faults:
		if !ok {
			o.faults = nil
			return nil
		}
		o.full = true
		o.scheduleWake(200 * time.Millisecond)
		return nil
	case ev, ok := <-o.events:
		if !ok {
			o.events = nil
			return nil
		}
		o.handleWatchEvent(ev)
		return nil
	case <-o.wake:
		return o.handleWake(ctx)
	}
}

func (o *observer) handleRefresh(ctx context.Context, complete chan struct{}) error {
	err := o.rescan(ctx)
	if err == nil && complete != nil {
		close(complete)
	}
	return err
}

func (o *observer) handleWatchEvent(ev fsnotify.Event) {
	isConfig := ev.Name == filepath.Join(o.store.dir, meter.PreferencesFile) || ev.Name == filepath.Join(o.store.dir, ProfilesFile)
	if filepath.Dir(ev.Name) == o.store.dir && !isConfig {
		return
	}
	known := o.isHotWatchPath(ev.Name)
	if !known && !isConfig && !ev.Has(fsnotify.Create|fsnotify.Rename|fsnotify.Remove) {
		return
	}
	o.full = o.full || !known || isConfig || ev.Has(fsnotify.Remove|fsnotify.Rename)
	o.scheduleWake(150 * time.Millisecond)
}

func (o *observer) isHotWatchPath(name string) bool {
	for _, f := range o.scanner.hot {
		if name == f.path || f.db && name == f.path+"-wal" {
			return true
		}
	}
	return false
}

func (o *observer) scheduleWake(delay time.Duration) {
	if o.wake != nil {
		return
	}
	o.wakeTimer.Reset(delay)
	o.wake = o.wakeTimer.C
}

func (o *observer) handleWake(ctx context.Context) error {
	o.wake = nil
	full := o.full
	o.full = false
	if full {
		return o.rescan(ctx)
	}
	return o.scanner.runUpdate(ctx, o.scanner.hot, scanHot)
}
