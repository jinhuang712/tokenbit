package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// One turn of an adapter: it says what is there, and gives what was used.

// extReader is an adapter as this loop asks it.
type extReader interface {
	adapter.Discoverer
	adapter.UsageReader
}

func openExec(reg adapter.RegisteredAdapter) extReader { return adapter.NewExecAdapter(reg) }

// extResult is how the turn of an adapter ended. What goes wrong with one source
// is told with that source, so that it does not hold up the others.
type extResult struct {
	watch   []string
	looked  bool  // its discovery succeeded
	quotas  error // of those that it reads offline, which hold nothing else up
	more    bool  // a source has more than fits one turn
	err     error
	sources map[extSource]error // that were read, and how that went
	resting map[extSource]bool  // that were found and left alone, after a failure
}

// failure joins everything that went wrong.
func (r extResult) failure() error {
	err := errors.Join(r.err, r.quotas)
	for _, failed := range r.sources {
		err = errors.Join(err, failed)
	}
	return err
}

// extErrorCode names a failure without a word of the adapter.
func extErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrInvalidBatch):
		return ErrInvalidBatch.Error()
	case errors.Is(err, errNoProgress):
		return errNoProgress.Error()
	case errors.Is(err, meter.ErrSettings):
		return meter.ErrSettings.Error()
	}
	if _, ok := errors.AsType[sqliteCodedError](err); ok {
		return "index_unavailable"
	}
	return adapter.ErrorCode(err)
}

// SyncAdaptersOnce scans and reads each enabled adapter once, or only those
// that are named. It tells of every failure, none of which stops the others.
func (s *Store) SyncAdaptersOnce(ctx context.Context, ids ...string) error {
	if s == nil || s.lock == nil {
		return sql.ErrTxDone
	}
	all, err := adapter.LoadRegistry(s.dir)
	if err != nil {
		return err
	}
	if err = s.markAdapters(ctx, all); err != nil {
		return err
	}
	_, failed := s.takeInbox(ctx, all)
	for _, reg := range all.Adapters {
		if !reg.Enabled || len(ids) > 0 && !slices.Contains(ids, reg.ID) {
			continue
		}
		if err := s.syncAdapter(ctx, reg, openExec(reg), nil).failure(); err != nil {
			failed = errors.Join(failed, fmt.Errorf("adapter %s: %w", reg.ID, err))
		}
	}
	return failed
}

// syncAdapter is one turn of an adapter: what is there, then what was used, then
// the quotas that lie in files. It leaves the sources alone that rest after a
// failure, and those of a client that its owner turned off.
func (s *Store) syncAdapter(ctx context.Context, reg adapter.RegisteredAdapter, reader extReader, rest map[extSource]bool) extResult {
	found, err := s.lookAdapter(ctx, reg, reader)
	if err != nil {
		return extResult{err: s.failedLook(ctx, reg.ID, err)}
	}
	out := extResult{watch: found.WatchPaths, looked: true, sources: map[extSource]error{}, resting: map[extSource]bool{}}
	prefs, err := meter.ReadPreferences(s.dir)
	if err != nil {
		out.err = errors.Join(meter.ErrSettings, err)
		return out
	}
	off := func(client string) bool { return slices.Contains(prefs.Disabled, client) }
	for _, p := range found.Profiles {
		if out.err = ctx.Err(); out.err != nil {
			return out
		}
		src := extSource{reg.ID, p.Client, p.Profile}
		switch {
		case off(p.Client):
			out.sources[src] = s.saveOutcome(ctx, extOutcome{source: src, name: p.Name, status: extDisabled})
		case rest[src]:
			out.resting[src] = true
		default:
			more, err := s.turnSource(ctx, reg, reader, p)
			out.more, out.sources[src] = out.more || more, err
		}
	}
	offers := slices.DeleteFunc(slices.Clone(found.Offers), func(o adapter.QuotaOffer) bool { return off(o.Client) })
	out.quotas = s.readLocalQuotas(ctx, reg, reader, offers)
	return out
}

// failedLook keeps why an adapter could not look. One whose bytes changed is not
// asked for a quota anymore either.
func (s *Store) failedLook(ctx context.Context, id string, err error) error {
	if ctx.Err() != nil {
		return err
	}
	if errors.Is(err, adapter.ErrDigestMismatch) {
		s.tellQuotas()
	}
	return errors.Join(err, s.saveDiscoveryError(ctx, id, extErrorCode(err)))
}

// lookAdapter has an adapter look, and keeps its names and what it found. One
// that cannot look only takes what is handed over, and says nothing about which
// profiles there are.
func (s *Store) lookAdapter(ctx context.Context, reg adapter.RegisteredAdapter, reader extReader) (adapter.DiscoveryResult, error) {
	looks := reg.Manifest.Can(adapter.CapDiscover)
	var found adapter.DiscoveryResult
	if looks {
		var err error
		if found, err = reader.Discover(ctx); err != nil {
			return found, err
		}
	}
	if err := s.SaveCatalog(ctx, reg.ID, reader.Descriptor()); err != nil {
		return found, err
	}
	if !looks {
		return found, s.forgetDiscovery(ctx, reg.ID)
	}
	return found, s.saveDiscovery(ctx, reg, found)
}

// turnSource reads one source. What goes wrong is kept with the source and ends
// nothing else.
func (s *Store) turnSource(ctx context.Context, reg adapter.RegisteredAdapter, reader extReader, p adapter.ProfileDiscovery) (more bool, err error) {
	o := extOutcome{source: extSource{reg.ID, p.Client, p.Profile}, name: p.Name, status: extReady}
	if !reg.Manifest.Can(adapter.CapUsage) {
		return false, s.saveOutcome(ctx, o)
	}
	more, err = s.syncSource(ctx, reader, o.source, o.name)
	if err == nil || ctx.Err() != nil {
		return more, err
	}
	o.status, o.code = extRestricted, extErrorCode(err)
	return false, errors.Join(fmt.Errorf("%s: %w", p.Client, err), s.saveOutcome(ctx, o))
}
