package index

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// How the usage of an adapter gets into the index. Each source is written by
// itself: whatever is wrong with one leaves the others and itself as they were.

const (
	maxSnapshotPages = 64  // held in memory until the last one is there
	maxPagesPerSync  = 100 // of a source, before others have their turn
	maxBlankPages    = 3   // one after the other, with nothing in them but a promise of more
	maxExtRejections = 1000
	maxHandedOver    = 64 // batches that are recognized when they come again
)

// errNoProgress reports an adapter that says there is more but gives nothing.
var errNoProgress = errors.New("no_progress")

// extStep says how a batch goes on from what its source had before, which is
// what its gaps and refusals are to those of before.
type extStep int

const (
	extAdvances extStep = iota // about what is new: they come on top
	extStands                  // nothing is new: what is missing is still missing
	extRestarts                // all of it once more: they begin anew
)

// extBatch is what one write takes of a source.
type extBatch struct {
	source  extSource
	file    string
	replace bool // a complete snapshot, in the place of what was there
	handed  bool // from somebody who may hand it over again
	step    extStep
	result  adapter.UsageResult
	cursor  *extCursor
	outcome extOutcome
}

// commitExt writes one batch with its cursor, or nothing of it. A snapshot like
// the one before changes no request, so that only the time of it is new.
func (s *Store) commitExt(ctx context.Context, b extBatch) error {
	content := b.content()
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		state, err := loadStream(ctx, tx, b.file)
		if err != nil {
			return err
		}
		if !b.replace || content == "" || content != state.Snapshot {
			state = extState(state, b, content)
			if err = writeRequests(ctx, tx, b, state); err != nil {
				return err
			}
		}
		if err = writeObservations(ctx, tx, b.source.windows(), b.result.Observations); err != nil {
			return err
		}
		return finishExt(ctx, tx, b, state.Cursor.Reasons)
	})
}

// finishExt keeps where to go on, and how it went.
func finishExt(ctx context.Context, tx *sql.Tx, b extBatch, gaps map[string]int) error {
	if b.cursor != nil {
		if err := saveExtCursor(ctx, tx, b.source, *b.cursor); err != nil {
			return err
		}
	}
	b.outcome.gaps = gaps
	if err := saveOutcomeTx(ctx, tx, b.outcome); err != nil {
		return err
	}
	return bumpRevision(ctx, tx)
}

// content is a digest of what the batch says, whatever the order. The readings
// of a snapshot do not count: each has a time of its own, and is kept anyway.
func (b extBatch) content() string {
	switch {
	case b.handed:
		return contentDigest(b.result.Events, b.result.Rejections, b.result.Observations, b.result.Gaps)
	case b.replace:
		return contentDigest(b.result.Events, b.result.Rejections, nil, b.result.Gaps)
	}
	return ""
}

// contentDigest gives nothing for what JSON cannot hold, which the index is
// about to refuse.
func contentDigest(events []meter.Event, refusals []meter.LimitRejection, readings []meter.Observation, gaps map[string]int) string {
	type timed struct { // with the times that the JSON of an event leaves out
		meter.Event
		Elapsed int64
		ToFirst *int64
	}
	inOrder := slices.Clone(events)
	// Of two events with one ID the later counts, so that their order stays.
	slices.SortStableFunc(inOrder, func(a, b meter.Event) int { return cmp.Compare(a.ID, b.ID) })
	h := sha256.New()
	out := json.NewEncoder(h)
	for _, e := range inOrder {
		if out.Encode(timed{e, e.ElapsedMS, e.ToFirstMS}) != nil {
			return ""
		}
	}
	if out.Encode([]any{sortedLines(refusals), sortedLines(readings), gaps}) != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sortedLines[T any](list []T) []string {
	out := make([]string, 0, len(list))
	for _, one := range list {
		line, err := json.Marshal(one)
		if err != nil {
			line = []byte(err.Error())
		}
		out = append(out, string(line))
	}
	slices.Sort(out)
	return out
}

// writeRequests takes the batch with the writer of every other source, and
// reckons the ledger again where requests changed.
func writeRequests(ctx context.Context, tx *sql.Tx, b extBatch, state stream) error {
	ch := change{key: b.file, state: state, replace: b.replace, events: b.result.Events}
	ch.forgetPauses()
	prefs, err := committedPreferences(ctx, tx)
	if err != nil {
		return err
	}
	w, err := newWriter(ctx, tx, prefs)
	if err != nil {
		return err
	}
	defer w.close()
	if err = w.apply(ch); err != nil {
		return err
	}
	if len(ch.events) == 0 && !ch.replace {
		return nil
	}
	_, err = projectLedger(ctx, tx, &prefs)
	return err
}

// writeObservations keeps the readings of quotas apart from the requests: those of
// a snapshot go with it, while a forecast rests on the readings of before.
func writeObservations(ctx context.Context, tx *sql.Tx, file string, list []meter.Observation) error {
	if len(list) == 0 {
		return nil
	}
	w := &writer{ctx: ctx, tx: tx}
	defer w.close()
	return w.saveObservations(file, list)
}

// committedPreferences are those that the rest of the ledger was reckoned with.
// Newer ones reach every request together, with the next scan.
func committedPreferences(ctx context.Context, tx *sql.Tx) (meter.Preferences, error) {
	var p meter.Preferences
	var data []byte
	if err := tx.QueryRowContext(ctx, "SELECT settings FROM observation").Scan(&data); err != nil {
		return p, err
	}
	return p, json.Unmarshal(data, &p)
}

// extState is the state of a source after a batch.
func extState(before stream, b extBatch, content string) stream {
	st := stream{Client: b.source.client, Profile: b.source.profile, HandedOver: before.HandedOver}
	gaps := b.result.Gaps
	if b.replace {
		st.Snapshot = content
	}
	if b.handed {
		if slices.Contains(st.HandedOver, content) {
			gaps = nil // its requests and refusals replace themselves, but a number cannot
		} else {
			st.HandedOver = append(slices.Clone(st.HandedOver), content)
			st.HandedOver = st.HandedOver[max(0, len(st.HandedOver)-maxHandedOver):]
		}
	}
	if b.step != extRestarts {
		st.Rejections, st.Cursor.Reasons, st.Modified = before.Rejections, before.Cursor.Reasons, before.Modified
	}
	st.Rejections = addRefusals(st.Rejections, b.result.Rejections)
	st.addGaps(gaps, b.step)
	return st
}

// addGaps counts what could not be told. No gap has a date, so that the time at
// which it was noticed stands for the latest that it can have.
func (st *stream) addGaps(gaps map[string]int, step extStep) {
	after := maps.Clone(st.Cursor.Reasons)
	if after == nil {
		after = make(map[string]int, len(gaps))
	}
	for reason, n := range gaps {
		if step == extStands {
			after[reason] = max(after[reason], n)
		} else {
			after[reason] = min(after[reason]+n, adapter.MaxGapCount)
		}
	}
	if !maps.Equal(after, st.Cursor.Reasons) {
		st.Modified = time.Now().UnixNano()
	}
	if st.Cursor.Reasons, st.Cursor.Skipped = after, 0; len(after) == 0 {
		st.Cursor.Reasons = nil
	}
	for _, n := range after {
		st.Cursor.Skipped += n
	}
}

// addRefusals adds those that are new. A snapshot can have any number of them,
// and nobody else gets to write to the index meanwhile.
func addRefusals(before, more []meter.LimitRejection) []meter.LimitRejection {
	seen := make(map[meter.LimitRejection]bool, len(before)+len(more))
	for _, v := range before {
		seen[refusalKey(v)] = true
	}
	out := slices.Clone(before)
	for _, v := range more {
		if key := refusalKey(v); !seen[key] {
			seen[key] = true
			out = append(out, v)
		}
	}
	return out[max(0, len(out)-maxExtRejections):]
}

// refusalKey is equal for the same refusal: a time has one form for each moment.
func refusalKey(v meter.LimitRejection) meter.LimitRejection {
	v.AsOf, v.Reset = v.AsOf.Round(0).UTC(), v.Reset.Round(0).UTC()
	return v
}

func loadStream(ctx context.Context, tx *sql.Tx, file string) (stream, error) {
	var st stream
	var data []byte
	err := tx.QueryRowContext(ctx, "SELECT state FROM streams WHERE file=?", file).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(data, &st)
}

// extReading reads one source to its end, or as far as its turn goes.
type extReading struct {
	store  *Store
	reader adapter.UsageReader
	source extSource
	name   string
	events int
	used   uses
	mode   string                // of the first page, and so of every other
	blank  int                   // pages one after the other without anything in them
	pages  []adapter.UsageResult // of a snapshot that is not whole yet
}

// syncSource reads what a source has gained. It reports whether there is more.
func (s *Store) syncSource(ctx context.Context, reader adapter.UsageReader, src extSource, name string) (more bool, err error) {
	at, err := s.extCursor(ctx, src)
	if err != nil {
		return false, err
	}
	r := &extReading{store: s, reader: reader, source: src, name: name, used: uses{}}
	req := adapter.UsageRequest{Client: src.client, Profile: src.profile}
	if at.mode == adapter.ModeIncremental {
		req.Cursor = at.at
	}
	for range maxPagesPerSync {
		page, err := reader.ReadUsage(ctx, req)
		if err != nil {
			return false, err
		}
		if err = r.take(ctx, req, page); err != nil || page.Complete {
			return false, err
		}
		req.Cursor, req.SnapshotID = page.NextCursor, page.SnapshotID
	}
	if len(r.pages) > 0 {
		return false, adapter.ErrOutputLimit
	}
	return true, nil
}

func (r *extReading) take(ctx context.Context, req adapter.UsageRequest, page adapter.UsageResult) error {
	if err := r.follows(req, page); err != nil {
		return err
	}
	r.events += len(page.Events)
	for _, e := range page.Events {
		r.used.note(e.Client, e.Connection, e.At)
	}
	if page.Mode == adapter.ModeSnapshot {
		return r.takeSnapshot(ctx, page)
	}
	step := extAdvances
	switch req.Cursor {
	case adapter.Cursor{}:
		step = extRestarts
	case page.NextCursor:
		step = extStands
	}
	return r.commit(ctx, page, step)
}

// follows checks that a page goes on where the one before it stopped, and that
// it goes on at all.
func (r *extReading) follows(req adapter.UsageRequest, page adapter.UsageResult) error {
	switch {
	case !page.Complete && page.NextCursor == req.Cursor:
		return errNoProgress
	case len(r.pages) > 0 && (page.Mode != adapter.ModeSnapshot || page.SnapshotID != r.pages[0].SnapshotID):
		return adapter.ErrSnapshot
	case r.mode != "" && page.Mode != r.mode:
		return fmt.Errorf("%w: another mode than the page before", adapter.ErrResult)
	}
	r.mode = page.Mode
	return r.notBlank(page)
}

// notBlank gives up on an adapter that always promises more and never tells
// anything. A few pages in between may well hold nothing.
func (r *extReading) notBlank(page adapter.UsageResult) error {
	if r.blank++; page.Complete || len(page.Events)+len(page.Rejections)+len(page.Observations)+len(page.Gaps) > 0 {
		r.blank = 0
	}
	if r.blank > maxBlankPages {
		return errNoProgress
	}
	return nil
}

// takeSnapshot holds the parts of a snapshot back until it is whole. One that
// breaks off leaves the one before it in its place.
func (r *extReading) takeSnapshot(ctx context.Context, page adapter.UsageResult) error {
	r.pages = append(r.pages, page)
	if !page.Complete {
		if len(r.pages) >= maxSnapshotPages {
			return adapter.ErrOutputLimit
		}
		return nil
	}
	whole := adapter.UsageResult{Mode: page.Mode, SnapshotID: page.SnapshotID, NextCursor: page.NextCursor, Complete: true}
	for _, part := range r.pages {
		whole.Events = append(whole.Events, part.Events...)
		whole.Rejections = append(whole.Rejections, part.Rejections...)
		whole.Observations = append(whole.Observations, part.Observations...)
		for reason, n := range part.Gaps {
			if whole.Gaps == nil {
				whole.Gaps = map[string]int{}
			}
			whole.Gaps[reason] += n
		}
	}
	return r.commit(ctx, whole, extRestarts)
}

func (r *extReading) commit(ctx context.Context, result adapter.UsageResult, step extStep) error {
	status := extReady
	if !result.Complete {
		status = extIndexing
	}
	return r.store.commitExt(ctx, extBatch{
		source: r.source, file: r.source.file(), replace: result.Mode == adapter.ModeSnapshot, step: step, result: result,
		cursor:  &extCursor{mode: result.Mode, snapshot: result.SnapshotID, at: result.NextCursor},
		outcome: extOutcome{source: r.source, name: r.name, status: status, events: r.events, used: r.used},
	})
}

// ingestUsage writes usage that was handed over. It has no cursor: it comes on
// top of what was handed over before, and what comes again changes nothing.
func (s *Store) ingestUsage(ctx context.Context, id string, list []adapter.SourceUsage) error {
	for _, u := range list {
		src, used := extSource{id, u.Client, u.Profile}, uses{}
		for _, e := range u.Result.Events {
			used.note(e.Client, e.Connection, e.At)
		}
		err := s.commitExt(ctx, extBatch{
			source: src, file: src.inbox(), handed: true, result: u.Result,
			outcome: extOutcome{source: src, status: extReady, events: len(u.Result.Events), used: used, beside: true},
		})
		if err != nil {
			return err
		}
	}
	return nil
}
