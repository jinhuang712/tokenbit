package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// insertFactSQL keeps the better of two measurements. An answer of Claude Code
// and a response of Codex were joined with the older one before.
const insertFactSQL = `INSERT INTO facts VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(file,id) DO UPDATE SET
 session=excluded.session,stamp=excluded.stamp,revised=excluded.revised,client=excluded.client,
 provider=excluded.provider,connection=excluded.connection,account=excluded.account,project=excluded.project,
 model=excluded.model,version=excluded.version,input=excluded.input,cached=excluded.cached,
 written=excluded.written,output=excluded.output,reasoning=excluded.reasoning,total=excluded.total,
 comparable=excluded.comparable,measured=excluded.measured,subscription=excluded.subscription,
 kind=excluded.kind,binding=excluded.binding,nano=excluded.nano,price=excluded.price,
 mirror=excluded.mirror,raw=excluded.raw,profile=excluded.profile,creator=excluded.creator,
 request_account=excluded.request_account,account_basis=excluded.account_basis
WHERE excluded.measured>facts.measured OR (excluded.measured=facts.measured AND (
 excluded.comparable>facts.comparable OR (excluded.comparable=facts.comparable AND (
 excluded.revised>=facts.revised OR excluded.client='claude' OR (excluded.client='codex' AND excluded.id LIKE 'r:%')))))`

type writer struct {
	ctx           context.Context
	tx            *sql.Tx
	insert        *sql.Stmt
	selectFact    *sql.Stmt
	insertLink    *sql.Stmt
	insertWindow  *sql.Stmt
	insertReqTime *sql.Stmt
	insertMsgTime *sql.Stmt
	insertOutput  *sql.Stmt
	prefs         meter.Preferences
	rerouted      bool // a part of an answer named another route than those before
}

var clearFileQueries = [...]string{
	"DELETE FROM facts WHERE file=?",
	"DELETE FROM links WHERE file=?",
	"DELETE FROM windows WHERE file=?",
	"DELETE FROM request_times WHERE file=?",
	"DELETE FROM message_times WHERE file=?",
	"DELETE FROM output_times WHERE file=?",
}

func newWriter(ctx context.Context, tx *sql.Tx, p meter.Preferences) (*writer, error) {
	stmt, err := tx.PrepareContext(ctx, insertFactSQL)
	if err != nil {
		return nil, err
	}
	return &writer{ctx: ctx, tx: tx, insert: stmt, prefs: p}, nil
}

func (w *writer) close() {
	for _, stmt := range []*sql.Stmt{w.insert, w.selectFact, w.insertLink, w.insertWindow, w.insertReqTime, w.insertMsgTime, w.insertOutput} {
		if stmt != nil {
			_ = stmt.Close()
		}
	}
}

// A response has one charge time. Enrich its counters independently of
// that time and never discard explicit (including conflicting) payer evidence.
func mergeResponse(a, b meter.Event) meter.Event {
	if b.At.Before(a.At) {
		a, b = b, a
	}
	if a.NoCache && !b.NoCache {
		a.Tokens, a.NoCache = b.Tokens, false
	}
	if a.AccountConflict || b.AccountConflict || a.Account != "" && b.Account != "" && a.Account != b.Account {
		a.Account, a.AccountConflict = "", true
	} else if a.Account == "" {
		a.Account = b.Account
	}
	if a.OutputMS == 0 {
		a.OutputMS = b.OutputMS
	}
	return a
}

// What a source got wrong is told apart from a failure of the index itself.
// The first concerns only that source, and the others can go on.
var (
	ErrInvalidEvent = errors.New("invalid_event")
	ErrInvalidBatch = errors.New("invalid_batch")
)

// What one request can come to at most, each far above anything real. SQLite adds
// the figures of all requests up in 64 bits and fails where they do not fit, so
// that one absurd figure would fail every query from then on.
const (
	maxEventTokens = 1_000_000_000_000
	maxEventMillis = hoursPerDay * 3600 * 1000
	maxReportedUSD = 1e6
)

func validateFact(e meter.Event) error {
	if e.ID == "" || e.Session == "" || e.At.IsZero() || !meter.Known(e.Client) {
		return fmt.Errorf("%w: %s identity", ErrInvalidEvent, e.Client)
	}
	if !validFactTokens(e) {
		return fmt.Errorf("%w: %s totals", ErrInvalidEvent, e.Client)
	}
	if !meter.Storable(e.At, e.Revised, e.OutputFrom, e.OutputUntil) {
		return fmt.Errorf("%w: %s time", ErrInvalidEvent, e.Client)
	}
	if !validMillis(e.OutputMS) || !validMillis(e.ElapsedMS) || e.ToFirstMS != nil && !validMillis(*e.ToFirstMS) {
		return fmt.Errorf("%w: %s duration", ErrInvalidEvent, e.Client)
	}
	if e.ReportedUSD != nil && !(*e.ReportedUSD >= 0 && *e.ReportedUSD <= maxReportedUSD) { // nor is NaN
		return fmt.Errorf("%w: %s cost", ErrInvalidEvent, e.Client)
	}
	return nil
}

func validMillis(ms int64) bool { return ms >= 0 && ms <= maxEventMillis }

// forgetPauses clears the durations that no reply has. A computer that slept
// through one says nothing about the speed of the model, and is no reason to
// refuse the log with everything else that is in it.
func (ch *change) forgetPauses() {
	for i := range ch.events {
		e := &ch.events[i]
		if e.ElapsedMS > maxEventMillis {
			e.ElapsedMS, e.ToFirstMS = 0, nil
		}
		if e.OutputMS > maxEventMillis {
			e.OutputMS = 0
		}
	}
	for i := range ch.messages {
		if m := &ch.messages[i]; m.DurationMS > maxEventMillis || m.Tokens > maxEventTokens {
			m.DurationMS, m.Tokens = 0, 0
		}
	}
}

// sanitizeBuiltIn keeps one corrupt figure in a single-file tool database from
// holding back every valid request beside it, recording each omission as a gap.
func (ch *change) sanitizeBuiltIn(client string, st *stream) {
	wholeDB := client == "opencode" || client == "antigravity" || client == "antigravity-cli"
	keep := ch.events[:0]
	for _, e := range ch.events {
		if !validReportedCost(e.ReportedUSD) {
			e.ReportedUSD = nil
			recordGap(st, "reported_cost_out_of_range")
		}
		if wholeDB && tokensExceedCap(e) {
			recordGap(st, "tokens_out_of_range")
			continue
		}
		keep = append(keep, e)
	}
	ch.events = keep
}

func validReportedCost(usd *float64) bool {
	return usd == nil || (*usd >= 0 && *usd <= maxReportedUSD)
}

func tokensExceedCap(e meter.Event) bool {
	return !e.NoUsage && (e.Total > maxEventTokens || e.WriteHour > maxEventTokens)
}

func recordGap(st *stream, reason string) {
	if st.Cursor.Reasons == nil {
		st.Cursor.Reasons = map[string]int{}
	}
	st.Cursor.Reasons[reason]++
	st.Cursor.Skipped++
}

// validate finds everything in a change that the index could not write down.
// What passes can then only fail with the index.
func (ch change) validate() error {
	for _, e := range ch.events {
		if err := validateFact(e); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidBatch, err)
		}
	}
	if !ch.state.storable() {
		return fmt.Errorf("%w: %s state", ErrInvalidBatch, ch.state.Client)
	}
	return nil
}

func (st stream) storable() bool {
	c := st.Cursor
	times := []time.Time{c.LastActivity}
	if c.Context != nil {
		times = append(times, c.Context.At)
	}
	if c.Limits != nil {
		times = append(times, c.Limits.AsOf)
	}
	for _, hit := range st.Rejections {
		times = append(times, hit.AsOf, hit.Reset)
	}
	return meter.Storable(times...)
}

// validFactTokens needs to look at the total alone for the most that a request
// can use, since everything else is a part of it.
func validFactTokens(e meter.Event) bool {
	return e.Total <= maxEventTokens && e.Input >= 0 && e.Output >= 0 && e.Total >= e.Input && e.Total-e.Input == e.Output &&
		e.Cached >= 0 && e.Written >= 0 && e.Cached <= e.Input && e.Written <= e.Input-e.Cached &&
		e.WriteHour >= 0 && e.WriteHour <= maxEventTokens && e.Reasoning >= 0 && e.Reasoning <= e.Output
}

func (w *writer) mergeExistingFact(file string, e meter.Event) (meter.Event, error) {
	if w.selectFact == nil {
		stmt, err := w.tx.PrepareContext(w.ctx, "SELECT "+storedColumns+" FROM facts WHERE file=? AND id=?")
		if err != nil {
			return e, err
		}
		w.selectFact = stmt
	}
	var stored storedEvent
	err := w.selectFact.QueryRowContext(w.ctx, file, e.ID).Scan(stored.places()...)
	if errors.Is(err, sql.ErrNoRows) {
		return e, nil
	}
	if err != nil {
		return e, err
	}
	before, err := stored.event()
	if err != nil {
		return e, err
	}
	if e.Client == "claude" {
		w.rerouted = w.rerouted || before.Connection != e.Connection
		adapter.MergeClaude(&before, e)
		return before, nil
	}
	return mergeResponse(before, e), nil
}

func (w *writer) writeFact(ch change, e meter.Event) error {
	e.Connection = cmp.Or(e.Connection, defaultConnection)
	// Native message IDs survive Claude streaming splits. Preserve the first
	// timestamp and every UUID across incremental commits.
	if !ch.replace && e.Client == "claude" || e.Client == "codex" && e.Basis == "response" {
		var err error
		if e, err = w.mergeExistingFact(ch.key, e); err != nil {
			return err
		}
	}
	return w.storeFact(ch.key, e)
}

func (w *writer) storeFact(file string, e meter.Event) error {
	a := w.prefs.Resolve(e)
	nano, price := w.prefs.Estimate(e)
	raw, err := packEvent(e)
	if err != nil {
		return err
	}
	rev := e.Revised
	if rev.IsZero() {
		rev = e.At
	}
	_, err = w.insert.ExecContext(w.ctx, file, e.ID, e.Session, e.At.UnixMilli(), rev.UnixMilli(), e.Client, e.Provider, e.Connection, a.Account, e.Project, e.Model, e.Version, e.Input, e.Cached, e.Written, e.Output, e.Reasoning, e.Total, !e.NoCache && !e.NoUsage, !e.NoUsage, a.Subscription, a.Kind, a.Basis, nano, price, e.MirrorSession, raw, e.Profile, e.Creator, e.Account, a.AccountBasis)
	if err != nil {
		return err
	}
	if err := w.storeOutputTime(file, e); err != nil {
		return err
	}
	return w.storeLinks(file, e.ID, e.MirrorIDs)
}

func (w *writer) storeLinks(file, factID string, mirrorIDs []string) error {
	if len(mirrorIDs) == 0 {
		return nil
	}
	if w.insertLink == nil {
		stmt, err := w.tx.PrepareContext(w.ctx, "INSERT OR IGNORE INTO links VALUES(?,?,?)")
		if err != nil {
			return err
		}
		w.insertLink = stmt
	}
	for _, id := range mirrorIDs {
		if id == "" {
			continue
		}
		if _, err := w.insertLink.ExecContext(w.ctx, file, factID, id); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) sample(file string, v meter.Sample) error {
	if !v.Valid() || !meter.Storable(v.AsOf, v.Reset) {
		return nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if w.insertWindow == nil {
		stmt, err := w.tx.PrepareContext(w.ctx, "INSERT OR REPLACE INTO windows VALUES(?,?,?,?)")
		if err != nil {
			return err
		}
		w.insertWindow = stmt
	}
	_, err = w.insertWindow.ExecContext(w.ctx, file, v.Group(), v.AsOf.UnixMilli(), data)
	return err
}

func (w *writer) clearFile(key string) error {
	for _, query := range clearFileQueries {
		if _, err := w.tx.ExecContext(w.ctx, query, key); err != nil {
			return err
		}
	}
	return nil
}

func encodeDiagnostics(st stream) ([]byte, error) {
	c := st.Cursor
	if len(st.Rejections) == 0 && c.Skipped == 0 && c.Unpaired == 0 && !c.AwaitingSnapshot && !c.Partial && c.Limits == nil && c.Context == nil {
		return nil, nil
	}
	diag := streamDiagnostics{
		Rejections: st.Rejections,
		Context:    c.Context, Skipped: c.Skipped, Unpaired: c.Unpaired, AwaitingSnapshot: c.AwaitingSnapshot,
		Partial: c.Partial, Limits: c.Limits, Reasons: c.Reasons, LastGap: c.LastGap, LastGapLine: c.LastGapLine,
	}
	return json.Marshal(diag)
}

func (w *writer) apply(ch change) error {
	if err := ch.validate(); err != nil {
		return err
	}
	if ch.replace {
		if err := w.clearFile(ch.key); err != nil {
			return err
		}
	}
	if err := w.writeStreamState(ch.key, ch.state); err != nil {
		return err
	}
	for _, v := range ch.events {
		if err := w.writeFact(ch, v); err != nil {
			return err
		}
	}
	if err := w.recordTimes(ch); err != nil {
		return err
	}
	return w.writeSamples(ch.key, ch.windows)
}

func (w *writer) writeStreamState(key string, st stream) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	diagnostics, err := encodeDiagnostics(st)
	if err != nil {
		return err
	}
	_, err = w.tx.ExecContext(w.ctx, "INSERT OR REPLACE INTO streams VALUES(?,?,?,?,?)", key, st.Client, st.Cursor.Session, data, diagnostics)
	return err
}

func (w *writer) writeSamples(key string, windows []meter.Sample) error {
	for _, v := range windows {
		if err := w.sample(key, v); err != nil {
			return err
		}
	}
	return nil
}

// sync takes in changed settings and prices, and reports whether there were any.
func (w *writer) sync(req commitParams) (bool, error) {
	if req.reload {
		return true, w.syncSettings()
	}
	return w.syncIfCatalogChanged()
}

func (w *writer) syncSettings() error {
	version, err := w.catalogVersion()
	if err != nil {
		return err
	}
	return w.applyLocalWindowsAndReprice(version)
}

func (w *writer) syncIfCatalogChanged() (bool, error) {
	version, err := w.catalogVersion()
	if err != nil || version == meter.PriceCatalog {
		return false, err
	}
	return true, w.applyLocalWindowsAndReprice(version)
}

func (w *writer) catalogVersion() (string, error) {
	var version string
	err := w.tx.QueryRowContext(w.ctx, "SELECT coalesce((SELECT value FROM metadata WHERE key='catalog'),'')").Scan(&version)
	return version, err
}

func (w *writer) applyLocalWindowsAndReprice(version string) error {
	if _, err := w.tx.ExecContext(w.ctx, "INSERT OR REPLACE INTO metadata VALUES('catalog',?)", meter.PriceCatalog); err != nil {
		return err
	}
	if _, err := w.tx.ExecContext(w.ctx, "DELETE FROM windows WHERE file='local'"); err != nil {
		return err
	}
	if err := w.writeSamples("local", w.prefs.Windows); err != nil {
		return err
	}
	return w.repriceIfNeeded(version)
}

func (w *writer) repriceIfNeeded(catalogVersion string) error {
	var oldData []byte
	if err := w.tx.QueryRowContext(w.ctx, "SELECT settings FROM observation").Scan(&oldData); err != nil {
		return err
	}
	var old meter.Preferences
	if err := json.Unmarshal(oldData, &old); err != nil {
		return err
	}
	if catalogVersion != meter.PriceCatalog || !slices.Equal(old.Bindings, w.prefs.Bindings) || !slices.Equal(old.Prices, w.prefs.Prices) {
		return w.reprice()
	}
	return nil
}

func (w *writer) applyAll(batch []change) error {
	for _, ch := range batch {
		if err := w.apply(ch); err != nil {
			return err
		}
	}
	return nil
}
