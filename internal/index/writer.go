package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jinhuang712/tokenbit/internal/adapter"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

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
 excluded.revised>=facts.revised OR (excluded.client='codex' AND excluded.id LIKE 'r:%')))))`

type writer struct {
	ctx           context.Context
	tx            *sql.Tx
	insert        *sql.Stmt
	selectRaw     *sql.Stmt
	insertLink    *sql.Stmt
	insertWindow  *sql.Stmt
	insertReqTime *sql.Stmt
	insertMsgTime *sql.Stmt
	insertOutput  *sql.Stmt
	prefs         meter.Preferences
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
	for _, stmt := range []*sql.Stmt{w.insert, w.selectRaw, w.insertLink, w.insertWindow, w.insertReqTime, w.insertMsgTime, w.insertOutput} {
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

func validateFact(e meter.Event) error {
	if e.ID == "" || e.Session == "" || e.At.IsZero() || !meter.Known(e.Client) {
		return fmt.Errorf("invalid %s identity", e.Client)
	}
	if !e.NoUsage && !validFactTokens(e) {
		return fmt.Errorf("invalid %s totals", e.Client)
	}
	return nil
}

func validFactTokens(e meter.Event) bool {
	return e.Input >= 0 && e.Output >= 0 && e.Total >= e.Input && e.Total-e.Input == e.Output &&
		e.Cached >= 0 && e.Written >= 0 && e.Cached <= e.Input && e.Written <= e.Input-e.Cached &&
		e.Reasoning >= 0 && e.Reasoning <= e.Output
}

func (w *writer) mergeExistingFact(file string, e meter.Event) (meter.Event, error) {
	if w.selectRaw == nil {
		stmt, err := w.tx.PrepareContext(w.ctx, "SELECT raw FROM facts WHERE file=? AND id=?")
		if err != nil {
			return e, err
		}
		w.selectRaw = stmt
	}
	var raw []byte
	err := w.selectRaw.QueryRowContext(w.ctx, file, e.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return e, nil
	}
	if err != nil {
		return e, err
	}
	var before meter.Event
	if err = json.Unmarshal(raw, &before); err != nil {
		return e, err
	}
	if e.Client == "claude" {
		adapter.MergeClaude(&before, e)
		return before, nil
	}
	return mergeResponse(before, e), nil
}

func (w *writer) writeFact(ch change, e meter.Event) error {
	if e.Connection == "" {
		e.Connection = "default"
	}
	if err := validateFact(e); err != nil {
		return err
	}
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
	raw, err := json.Marshal(e)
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
	if !v.Valid() {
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

func (w *writer) syncSettings() error {
	version, err := w.catalogVersion()
	if err != nil {
		return err
	}
	return w.applyLocalWindowsAndReprice(version)
}

func (w *writer) syncIfCatalogChanged() (bool, error) {
	version, err := w.catalogVersion()
	if err != nil || version == meter.Catalog {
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
	if _, err := w.tx.ExecContext(w.ctx, "INSERT OR REPLACE INTO metadata VALUES('catalog',?)", meter.Catalog); err != nil {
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
	if catalogVersion != meter.Catalog || !slices.Equal(old.Bindings, w.prefs.Bindings) || !slices.Equal(old.Prices, w.prefs.Prices) {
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
