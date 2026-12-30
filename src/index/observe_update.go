package index

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
)

type scanMode uint8

const (
	scanHot scanMode = iota
	scanFull
)

type sessionKey struct{ profile, id string }

type forkRetry struct {
	file
	mode            scanMode
	session, parent sessionKey
}

type updatePass struct {
	scanner     *scanner
	mode        scanMode
	batch       []change
	retries     []forkRetry
	dirty       bool
	count       int
	segments    map[sessionKey]map[string][]string
	parentCache map[sessionKey]map[string]bool
	visited     map[string]bool // transcripts of Claude Code
}

func (a *scanner) runUpdate(ctx context.Context, files []file, mode scanMode) error {
	p := &updatePass{
		scanner:     a,
		mode:        mode,
		parentCache: map[sessionKey]map[string]bool{},
		visited:     map[string]bool{},
	}
	return p.run(ctx, files)
}

func (p *updatePass) run(ctx context.Context, files []file) error {
	lastHot := time.Now()
	for i, v := range files {
		if err := p.readFile(ctx, v, p.mode, nil); err != nil {
			return err
		}
		var err error
		if lastHot, err = p.maybeRefreshHot(ctx, i, lastHot); err != nil {
			return err
		}
	}
	// Read legacy forks only after regular segments, and resolve nested forks
	// after all the known segments of their own parent.
	if len(p.retries) > 0 {
		if err := p.resolveForks(ctx); err != nil {
			return err
		}
	}
	if p.mode == scanFull || p.dirty || len(p.batch) > 0 {
		return p.flush(ctx)
	}
	return nil
}

func (p *updatePass) maybeRefreshHot(ctx context.Context, index int, lastHot time.Time) (time.Time, error) {
	// Do not starve ongoing work behind a large initial import.
	if p.mode != scanFull || index < len(p.scanner.hot) || time.Since(lastHot) <= 900*time.Millisecond {
		return lastHot, nil
	}
	if err := p.refreshHotFiles(ctx); err != nil {
		return lastHot, err
	}
	return time.Now(), nil
}

func (p *updatePass) refreshHotFiles(ctx context.Context) error {
	if len(p.batch) > 0 {
		if err := p.flush(ctx); err != nil {
			return err
		}
	}
	clear(p.visited) // they can have grown since
	for _, h := range p.scanner.hot {
		if err := p.readFile(ctx, h, scanHot, nil); err != nil {
			return err
		}
	}
	return nil
}

func (p *updatePass) readFile(ctx context.Context, v file, mode scanMode, parents func(string) map[string]bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := p.readParent(ctx, v); err != nil {
		return err
	}
	prev := p.state(v.key)
	v.inherited = p.inheritedRoute(v, prev)
	ch, err := p.scanner.read(ctx, v, prev, parents)
	if fork, ok := errors.AsType[*codex.DeferredFork](err); ok {
		if mode == scanFull || p.mode != scanFull {
			p.retries = append(p.retries, forkRetry{v, mode, sessionKey{v.profile, fork.Session}, sessionKey{v.profile, fork.Parent}})
		}
		return nil
	}
	p.updateSourceProgress(v, prev, ch, mode)
	p.recordOutcome(v, prev, ch, err)
	if err := p.flushIfDue(ctx); err != nil || ch == nil {
		return err
	}
	return p.rereadSubagents(ctx, v)
}

func (p *updatePass) flushIfDue(ctx context.Context) error {
	if len(p.batch) >= 32 || p.count >= 1500 || len(p.batch) > 0 && time.Since(p.scanner.last) > 400*time.Millisecond {
		return p.flush(ctx)
	}
	return nil
}

// read refuses a batch that the index cannot take, before it can hold up those
// of other files. What the file gave before stays. The same file would only give
// the same batch, so it is not read again until somebody writes to it.
func (a *scanner) read(ctx context.Context, v file, prev stream, parents func(string) map[string]bool) (*change, error) {
	if before, ok := a.refused[v.key]; ok {
		if _, now, err := prepareStream(v); err == nil && isSameFile(now, before) {
			return nil, ErrInvalidBatch
		}
		delete(a.refused, v.key)
	}
	decode := a.decode
	if decode == nil {
		decode = readChange
	}
	ch, err := decode(ctx, v, prev, parents)
	if err != nil || ch == nil {
		return nil, err
	}
	if err = ch.validate(); err != nil {
		if a.refused == nil {
			a.refused = map[string]stream{}
		}
		a.refused[v.key] = stream{FileID: ch.state.FileID, Size: ch.state.Size, Modified: ch.state.Modified, Signature: ch.state.Signature}
		return nil, err
	}
	return ch, nil
}

func isSameFile(now, before stream) bool { return now.FileID == before.FileID && now.untouched(before) }

func (p *updatePass) updateSourceProgress(v file, prev stream, ch *change, mode scanMode) {
	if mode != scanFull && (v.client != "opencode" || ch == nil) {
		return
	}
	for i := range p.scanner.status.Sources {
		src := &p.scanner.status.Sources[i]
		if src.Profile == v.profile {
			applySourceProgress(src, v.client, prev, ch, mode)
		}
	}
}

func applySourceProgress(src *Source, client string, prev stream, ch *change, mode scanMode) {
	if mode == scanFull {
		src.Pending--
	}
	if client != "opencode" {
		return
	}
	src.OpenCodeLoginStore = prev.OpenCodeLoginStore
	if ch != nil {
		src.OpenCodeLoginStore = ch.state.OpenCodeLoginStore
	}
}

func (p *updatePass) recordOutcome(v file, prev stream, ch *change, err error) {
	failures := p.scanner.failed[v.profile]
	old := failures[v.key]
	if err != nil {
		failures[v.key] = classifyReadError(v, err)
	} else {
		delete(failures, v.key)
		if ch != nil {
			p.appendBatchChange(prev, *ch)
		}
	}
	p.dirty = p.dirty || old != failures[v.key]
}

func classifyReadError(v file, err error) string {
	switch {
	case errors.Is(err, os.ErrPermission):
		return "permission_denied"
	case errors.Is(err, codex.ErrParent):
		return "unresolved_fork"
	case errors.Is(err, ErrInvalidBatch):
		return ErrInvalidBatch.Error()
	case errors.Is(err, errUnsupportedClient):
		return errUnsupportedClient.Error()
	case v.db:
		return "database_snapshot_unavailable"
	default:
		return "read_failed"
	}
}

func (p *updatePass) appendBatchChange(prev stream, ch change) {
	p.batch = append(p.batch, ch)
	p.count += len(ch.events)
	for _, v := range ch.events {
		p.scanner.used.note(v.Client, v.Connection, v.At)
	}
	if p.segments != nil {
		prior := sessionKey{prev.Profile, prev.Cursor.Session}
		delete(p.segments[prior], ch.key)
		delete(p.parentCache, prior)
		p.setSegment(ch.key, ch.state)
	}
}

func (p *updatePass) setSegment(id string, st stream) {
	if st.Cursor.Session == "" || st.Client != "codex" {
		return
	}
	key := sessionKey{st.Profile, st.Cursor.Session}
	if p.segments[key] != nil {
		p.segments[key][id] = st.Cursor.Started
		delete(p.parentCache, key)
	}
}

func (p *updatePass) parentTurns(key sessionKey) map[string]bool {
	if known, ok := p.parentCache[key]; ok {
		return known
	}
	turns := map[string]bool{}
	for _, started := range p.segments[key] {
		for _, v := range started {
			turns[v] = true
		}
	}
	p.parentCache[key] = turns
	return turns
}

func (p *updatePass) indexForkParents() {
	// Index only the parents needed by this pass. The uncommitted batch
	// supersedes an older cursor for the same physical file.
	p.segments = map[sessionKey]map[string][]string{}
	for _, fork := range p.retries {
		p.segments[fork.parent] = map[string][]string{}
	}
	for id, st := range p.scanner.states {
		p.setSegment(id, st)
	}
	for _, ch := range p.batch {
		prev := p.scanner.states[ch.key]
		delete(p.segments[sessionKey{prev.Profile, prev.Cursor.Session}], ch.key)
		p.setSegment(ch.key, ch.state)
	}
}

func (p *updatePass) resolveForks(ctx context.Context) error {
	p.indexForkParents()
	remaining := map[sessionKey]int{}
	waiting := map[sessionKey][]forkRetry{}
	for _, fork := range p.retries {
		remaining[fork.session]++
	}
	ready := make([]forkRetry, 0, len(p.retries))
	for _, fork := range p.retries {
		if remaining[fork.parent] == 0 {
			ready = append(ready, fork)
		} else {
			waiting[fork.parent] = append(waiting[fork.parent], fork)
		}
	}
	for i := 0; i < len(ready); i++ {
		fork := ready[i]
		if err := p.readFile(ctx, fork.file, fork.mode, func(id string) map[string]bool {
			return p.parentTurns(sessionKey{fork.profile, id})
		}); err != nil {
			return err
		}
		remaining[fork.session]--
		if remaining[fork.session] == 0 {
			ready = append(ready, waiting[fork.session]...)
			delete(waiting, fork.session)
		}
	}
	return p.readWaitingForks(ctx, waiting)
}

func (p *updatePass) readWaitingForks(ctx context.Context, waiting map[sessionKey][]forkRetry) error {
	for _, forks := range waiting {
		for _, fork := range forks {
			if err := p.readFile(ctx, fork.file, fork.mode, func(string) map[string]bool { return nil }); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *updatePass) flush(ctx context.Context) error {
	now := time.Now().UTC()
	for i := range p.scanner.status.Sources {
		updateSourceStatus(&p.scanner.status.Sources[i], p.scanner.failed, p.mode, now)
	}
	p.scanner.status.Used = p.scanner.used.list()
	used, err := p.scanner.store.commitScan(ctx, commitParams{batch: p.batch, state: p.scanner.status, prefs: p.scanner.prefs, reload: p.scanner.reload})
	if err != nil {
		return err
	}
	p.scanner.status.Used, p.scanner.used = used, usesOf(used)
	for _, ch := range p.batch {
		p.scanner.states[ch.key] = ch.state
	}
	p.scanner.reload = false
	p.scanner.last = time.Now()
	p.batch = nil
	p.count = 0
	p.dirty = false
	p.scanner.notify()
	return nil
}

func updateSourceStatus(v *Source, failed map[string]map[string]string, mode scanMode, now time.Time) {
	if v.Status == "disabled" {
		return
	}
	v.Errors = map[string]int{}
	for _, e := range failed[v.Profile] {
		v.Errors[e]++
	}
	v.Failed = len(failed[v.Profile])
	if v.Files > 0 {
		v.Status = "ready"
	}
	switch {
	case v.Failed > 0:
		v.Status = "restricted"
	case v.Pending > 0:
		v.Status = "indexing"
	case mode == scanFull && v.Files > 0:
		v.LastSuccess = now
	}
}
