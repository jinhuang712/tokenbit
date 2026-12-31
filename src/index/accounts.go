package index

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// resolveCopiesSQL is for a part of the changed requests. Copies of an answer of
// Claude Code that name different routes leave its route and its plan open. The
// copies without usage have a say in that as well. The other tools name the same
// answer by a connection of their own, and the replays of Codex go by the first.
const resolveCopiesSQL = `
 WITH rerouted AS MATERIALIZED (
 SELECT id FROM facts WHERE client='claude' AND id IN (SELECT id FROM changed WHERE id>?1 AND id<=?2)
 GROUP BY id HAVING min(provider)!=max(provider) OR min(connection)!=max(connection)
 ), evidence AS MATERIALIZED (
 SELECT id,
  CASE WHEN min(profile)=max(profile) THEN min(profile) ELSE 'multiple' END AS scope,
  CASE WHEN min(creator)=max(creator) THEN min(creator) ELSE 'multiple' END AS author,
  max(account_basis='conflicting_request_accounts') AS disputed,
  count(DISTINCT nullif(request_account,'')) AS direct_count,
  max(request_account) AS direct_id,
  min(account)!=max(account) OR max(account_basis='conflicting_bindings') AS ambiguous,
  min(subscription)!=max(subscription) OR min(kind)!=max(kind) AS inconsistent_plan,
  max(request_account!='' AND binding='conflicting_bindings') AS direct_conflict,
  count(DISTINCT subscription||'|'||kind) FILTER(WHERE request_account!='' AND binding='local_binding') AS plans,
  max(subscription) FILTER(WHERE request_account!='' AND binding='local_binding') AS direct_plan,
  max(kind) FILTER(WHERE request_account!='' AND binding='local_binding') AS direct_kind,
  id IN (SELECT id FROM rerouted) AS rerouted
 FROM facts WHERE id IN (SELECT id FROM changed WHERE id>?1 AND id<=?2) AND (measured OR id IN (SELECT id FROM rerouted))
 GROUP BY id HAVING count(*)>1
 ), decision AS (
 SELECT *,disputed OR direct_count>1 AS conflict,
  rerouted OR disputed OR direct_count>1 OR CASE WHEN direct_count=1 THEN direct_conflict OR plans>1 ELSE ambiguous OR inconsistent_plan END AS plan_conflict
 FROM evidence
 )
 UPDATE ledger AS l SET
 profile=d.scope,creator=d.author,
 provider=CASE WHEN d.rerouted THEN 'unknown' ELSE l.provider END,
 connection=CASE WHEN d.rerouted THEN 'conflicting' ELSE l.connection END,
 request_account=CASE WHEN d.conflict THEN '' ELSE d.direct_id END,
 account=CASE WHEN d.conflict THEN 'unknown' WHEN d.direct_count=1 THEN d.direct_id WHEN d.ambiguous THEN 'unknown' ELSE l.account END,
 account_basis=CASE WHEN d.conflict THEN 'conflicting_request_accounts' WHEN d.direct_count=1 THEN 'request_account'
 WHEN d.ambiguous THEN 'conflicting_copies' ELSE l.account_basis END,
 subscription=CASE WHEN d.plan_conflict THEN 'unknown' WHEN d.direct_count=1 THEN coalesce(d.direct_plan,'unknown') ELSE l.subscription END,
 kind=CASE WHEN d.plan_conflict THEN 'unknown' WHEN d.direct_count=1 THEN coalesce(d.direct_kind,'unknown') ELSE l.kind END,
 binding=CASE WHEN d.plan_conflict THEN 'conflicting_copies' WHEN d.direct_count=1 THEN
  CASE WHEN d.plans=1 THEN 'local_binding' ELSE 'no_billing_evidence' END ELSE l.binding END
 FROM decision d WHERE l.id=d.id
 RETURNING id,CASE WHEN client='codex' AND id GLOB 'r:*' THEN
 (SELECT min(f.stamp)<>max(f.stamp) FROM facts f WHERE f.id=ledger.id AND f.measured) ELSE 0 END,
 connection='conflicting'`

const importV2SQL = `
 INSERT INTO streams SELECT * FROM old.streams;
 INSERT INTO links SELECT * FROM old.links;
 INSERT INTO muted SELECT * FROM old.muted;
 INSERT INTO windows SELECT * FROM old.windows WHERE coalesce(json_extract(CAST(sample AS TEXT),'$.account'),'')!='';
 INSERT INTO facts SELECT file,id,session,stamp,revised,client,provider,connection,'unknown',project,model,version,
 input,cached,written,output,reasoning,total,comparable,measured,subscription,kind,binding,nano,price,mirror,
 CAST(json_set(json_remove(CAST(raw AS TEXT),'$.account'),'$.creator',account,'$.profile','legacy') AS BLOB),
 'legacy',account,'',CASE WHEN account='' THEN 'no_account_evidence' ELSE 'creator_only' END
 FROM old.facts;
 INSERT OR REPLACE INTO observation SELECT id,revision+1,checked,status,settings FROM old.observation;
 INSERT INTO metadata SELECT key,value FROM old.metadata WHERE key='catalog';
 INSERT INTO metadata VALUES('accounts_v3','copied');`

// The v2 account column held a creator hash on Codex, never a receipt.
// Copy the committed snapshot once, keeping the old file usable by v2. Files
// still present are subsequently replayed with their actual profile keys.
func (s *Store) importV2() error {
	ctx := context.Background()
	var migrated bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM metadata WHERE key='accounts_v3')").Scan(&migrated); err != nil || migrated {
		return err
	}
	path, err := filepath.Abs(filepath.Join(s.dir, "usage-v2.db"))
	if err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		_, err = s.db.ExecContext(ctx, "INSERT INTO metadata VALUES('accounts_v3','empty')")
		return err
	}
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("invalid_legacy_index")
	}
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	if _, err = s.db.ExecContext(ctx, "ATTACH DATABASE ? AS old", uri.String()); err != nil {
		return err
	}
	defer func() { _, _ = s.db.ExecContext(ctx, "DETACH DATABASE old") }()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, importV2SQL); err != nil {
		return err
	}
	if _, err = projectLedger(context.Background(), tx, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// Copies with the same stable request ID contribute one measurement. Prefer
// direct account evidence independently of the winning measurement. Never let
// lexical filename order decide between incompatible manual assignments.
func resolveCopies(ctx context.Context, tx *sql.Tx, prefs *meter.Preferences, part ledgerPart) (rerouted bool, err error) {
	replays, rerouted, err := findReplayedResponses(ctx, tx, prefs, part)
	if err != nil {
		return false, err
	}
	for _, id := range replays {
		if err := alignResponse(ctx, tx, id, *prefs); err != nil {
			return false, err
		}
	}
	return rerouted, nil
}

func findReplayedResponses(ctx context.Context, tx *sql.Tx, prefs *meter.Preferences, part ledgerPart) (replays []string, rerouted bool, err error) {
	rows, err := tx.QueryContext(ctx, resolveCopiesSQL, part.after, part.until)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var differentTimes, conflict bool
		if err := rows.Scan(&id, &differentTimes, &conflict); err != nil {
			return nil, false, err
		}
		rerouted = rerouted || conflict
		if prefs != nil && differentTimes {
			replays = append(replays, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	return replays, rerouted, rows.Close()
}

// A replay can improve cache evidence without moving the request to a
// different account or billing cycle. Keep source facts untouched so removing
// a copy reselects the best remaining evidence. Delete + insert also moves
// the charge through the normal trend triggers in this same transaction.
func alignResponse(ctx context.Context, tx *sql.Tx, id string, prefs meter.Preferences) error {
	var original, measurement, profile, creator, request string
	var raw, counters storedEvent
	var a meter.Attribution
	places := append([]any{&original, &measurement, &profile, &creator, &request, &a.Account, &a.AccountBasis, &a.Subscription, &a.Kind, &a.Basis}, raw.places()...)
	err := tx.QueryRowContext(ctx, `
 SELECT o.file,m.file,l.profile,l.creator,l.request_account,l.account,l.account_basis,l.subscription,l.kind,l.binding,`+storedColumnsOf("o")+","+storedColumnsOf("m")+`
 FROM ledger l JOIN facts o ON o.id=l.id JOIN facts m ON m.rowid=(
     SELECT rowid FROM facts WHERE id=l.id AND measured ORDER BY comparable DESC,stamp,file LIMIT 1
 )
 WHERE l.id=? AND o.measured ORDER BY o.stamp,o.comparable DESC,o.file LIMIT 1`, id).Scan(append(places, counters.places()...)...)
	if err != nil {
		return err
	}
	first, err := raw.event()
	if err != nil {
		return err
	}
	best, err := counters.event()
	if err != nil {
		return err
	}
	e := mergeResponse(first, best)
	// resolveCopies has already considered payer evidence from every file.
	e.Account, e.AccountConflict = request, a.AccountBasis == "conflicting_request_accounts"
	if profile != "multiple" && creator != "multiple" {
		a = prefs.Resolve(e)
	}
	nano, price := prefs.Estimate(e)
	if _, err = tx.ExecContext(ctx, "DELETE FROM ledger WHERE id=?", id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
 INSERT INTO ledger
 SELECT o.file,o.id,o.session,o.stamp,o.client,o.provider,o.connection,?,o.project,o.model,o.version,
 m.input,m.cached,m.written,m.output,m.reasoning,m.total,m.comparable,m.measured,?,?,?,?,?,?,?,?,?
 FROM facts o JOIN facts m ON m.id=o.id WHERE o.id=? AND o.file=? AND m.file=?`,
		a.Account, a.Subscription, a.Kind, a.Basis, nano, price, profile, creator, request, a.AccountBasis, id, original, measurement)
	return err
}

type repriceUpdate struct {
	rowid int64
	attr  meter.Attribution
	nano  *int64
	price string
}

// Re-evaluate only the derived fields. Rebinding must not modify measured facts.
func (w *writer) reprice() error {
	update, err := w.tx.PrepareContext(w.ctx, "UPDATE facts SET subscription=?,kind=?,binding=?,nano=?,price=?,account=?,account_basis=? WHERE rowid=?")
	if err != nil {
		return err
	}
	defer func() { _ = update.Close() }()
	var last int64
	for {
		batch, next, err := w.scanRepriceBatch(last)
		if err != nil || next == last {
			return err
		}
		last = next
		for _, item := range batch {
			if _, err = update.ExecContext(w.ctx, item.attr.Subscription, item.attr.Kind, item.attr.Basis, item.nano, item.price, item.attr.Account, item.attr.AccountBasis, item.rowid); err != nil {
				return err
			}
		}
	}
}

func (w *writer) scanRepriceBatch(after int64) ([]repriceUpdate, int64, error) {
	rows, err := w.tx.QueryContext(w.ctx, "SELECT rowid,subscription,kind,binding,nano,price,account,account_basis,"+storedColumns+" FROM facts WHERE rowid>? ORDER BY rowid LIMIT 512", after)
	if err != nil {
		return nil, after, err
	}
	defer func() { _ = rows.Close() }()
	var batch []repriceUpdate
	last := after
	for rows.Next() {
		item, rowid, changed, err := w.checkFactReprice(rows)
		if err != nil {
			return nil, last, err
		}
		last = rowid
		if changed {
			batch = append(batch, item)
		}
	}
	return batch, last, rows.Err()
}

func (w *writer) checkFactReprice(rows *sql.Rows) (repriceUpdate, int64, bool, error) {
	var rowid int64
	var stored storedEvent
	var prevAccount, prevBasis, prevSub, prevKind, prevBinding, prevPrice string
	var prevNano *int64
	if err := rows.Scan(append([]any{&rowid, &prevSub, &prevKind, &prevBinding, &prevNano, &prevPrice, &prevAccount, &prevBasis}, stored.places()...)...); err != nil {
		return repriceUpdate{}, 0, false, err
	}
	e, err := stored.event()
	if err != nil {
		return repriceUpdate{}, rowid, false, err
	}
	attr := w.prefs.Resolve(e)
	nano, price := w.prefs.Estimate(e)
	same := attr.Account == prevAccount && attr.AccountBasis == prevBasis &&
		attr.Subscription == prevSub && attr.Kind == prevKind && attr.Basis == prevBinding &&
		price == meter.Relabel(prevPrice) && equalNano(nano, prevNano) // a new date alone would write the whole ledger again
	if same {
		return repriceUpdate{}, rowid, false, nil
	}
	return repriceUpdate{rowid: rowid, attr: attr, nano: nano, price: price}, rowid, true, nil
}

func equalNano(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
