package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// signLife is how long a sign of a subscription counts: one billing period,
// and some days for a payment that is recorded late.
const signLife = 35 * 24 * time.Hour

// The signs of a subscription, the surest first.
const (
	signRecorded = "recorded"      // the owner told of it
	signCheck    = "quota_check"   // the owner lets its quota be checked
	signReading  = "quota_reading" // a tool wrote down its quota
	signUsage    = "usage"         // a tool worked through a connection that usually belongs to it

	signAdapter = "adapter_discovery" // an adapter saw a login or a setting of it
)

var signOrder = []string{signRecorded, signCheck, signReading, signUsage, signAdapter}

// Use is when a tool last worked through one of its connections.
type Use struct {
	Client     string    `json:"client"`
	Connection string    `json:"connection"`
	Last       time.Time `json:"last"`
}

// Found is a subscription that this computer shows signs of. That says neither
// that it is paid for, nor that anything may be asked about it online.
type Found struct {
	Subscription string    `json:"subscription"`
	Signs        []string  `json:"signs"`
	Last         time.Time `json:"last_sign,omitzero"` // of a reading, a payment or usage
	Seen         bool      `json:"-"`                  // the owner has met it on the configuration page
}

const seenKey = "seen_subscriptions"

// MarkSeen records the subscriptions that the configuration page has shown.
func (s *Store) MarkSeen(ctx context.Context, found []Found) error {
	if !slices.ContainsFunc(found, func(f Found) bool { return !f.Seen }) {
		return nil
	}
	var subscriptions []string
	for _, one := range found {
		subscriptions = append(subscriptions, one.Subscription)
	}
	data, err := json.Marshal(subscriptions)
	if err != nil {
		return err
	}
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO metadata VALUES(?,?)", seenKey, string(data))
		return err
	})
}

// subscriptions answers with what was found instead of the use behind it.
func (r *Report) subscriptions(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences) error {
	defer func() { r.Used = nil }()
	if !q.Desktop && q.Command != "discover" {
		return nil
	}
	r.find(p, q.Now)
	return r.loadSeen(ctx, tx)
}

func (r *Report) loadSeen(ctx context.Context, tx *sql.Tx) error {
	var data string
	err := tx.QueryRowContext(ctx, "SELECT value FROM metadata WHERE key=?", seenKey).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var seen []string
	_ = json.Unmarshal([]byte(data), &seen) // a broken list only makes them new once more
	for i := range r.Found {
		r.Found[i].Seen = slices.Contains(seen, r.Found[i].Subscription)
	}
	return nil
}

type finder struct {
	now  time.Time
	subs map[string]*Found
}

func (f finder) add(subscription, sign string, at time.Time) {
	if subscription == "" || !at.IsZero() && f.now.Sub(at) > signLife {
		return
	}
	one := f.subs[subscription]
	if one == nil {
		one = &Found{Subscription: subscription}
		f.subs[subscription] = one
	}
	if !slices.Contains(one.Signs, sign) {
		one.Signs = append(one.Signs, sign)
	}
	if at.After(one.Last) {
		one.Last = at
	}
}

func (f finder) recorded(p meter.Preferences) {
	for key := range p.BillingDays {
		if subscription, _, _ := strings.Cut(key, ":"); subscription != "default" {
			f.add(subscription, signRecorded, time.Time{})
		}
	}
	for subscription := range p.Plans {
		f.add(subscription, signRecorded, time.Time{})
	}
	for _, v := range p.Payments {
		f.add(v.Subscription, signRecorded, v.At)
	}
	for _, v := range p.Bindings {
		if v.Until.IsZero() || v.Until.After(f.now) {
			f.add(v.Subscription, signRecorded, time.Time{})
		}
	}
}

// hinted counts what an adapter saw for as long as any other sign, from the time
// that it names or else from its last look.
func (f finder) hinted(v extHint) {
	at := v.last
	if at.IsZero() || at.After(v.scanned) {
		at = v.scanned
	}
	if !at.IsZero() {
		f.add(v.subscription, signAdapter, at)
	}
}

// find lists the subscriptions from what the index holds already.
func (r *Report) find(p meter.Preferences, now time.Time) {
	f, catalog := finder{now: now, subs: map[string]*Found{}}, r.Catalog.OrBuiltin()
	f.recorded(p)
	for _, v := range r.Quota {
		if v.Enabled {
			f.add(v.Subscription, signCheck, time.Time{})
		}
	}
	for _, v := range r.Windows {
		f.add(v.Subscription, signReading, v.AsOf)
	}
	for _, v := range r.Observations {
		f.add(v.Subscription, signReading, v.AsOf)
	}
	for _, v := range r.Used {
		f.add(catalog.Candidate(v.Client, cmp.Or(v.Connection, defaultConnection)), signUsage, v.Last)
	}
	for _, v := range r.hinted {
		f.hinted(v)
	}
	r.Found = make([]Found, 0, len(f.subs))
	for _, one := range f.subs {
		slices.SortFunc(one.Signs, func(a, b string) int {
			return cmp.Compare(slices.Index(signOrder, a), slices.Index(signOrder, b))
		})
		r.Found = append(r.Found, *one)
	}
	slices.SortFunc(r.Found, func(a, b Found) int {
		return cmp.Or(cmp.Compare(catalog.CandidateRank(a.Subscription), catalog.CandidateRank(b.Subscription)), cmp.Compare(a.Subscription, b.Subscription))
	})
}

type connectionKey struct{ client, connection string }

// uses remembers when each connection was last at work, so that no query has
// to look through the requests for it.
type uses map[connectionKey]time.Time

func (u *uses) note(client, connection string, at time.Time) {
	if *u == nil {
		*u = uses{}
	}
	key := connectionKey{client, cmp.Or(connection, defaultConnection)}
	if at.After((*u)[key]) {
		(*u)[key] = at
	}
}

func (u uses) list() []Use {
	out := make([]Use, 0, len(u))
	for key, at := range u {
		out = append(out, Use{key.client, key.connection, at})
	}
	slices.SortFunc(out, func(a, b Use) int {
		return cmp.Or(cmp.Compare(a.Client, b.Client), cmp.Compare(a.Connection, b.Connection))
	})
	return out
}

func usesOf(list []Use) uses {
	u := uses{}
	for _, v := range list {
		u.note(v.Client, v.Connection, v.Last)
	}
	return u
}

// hasUnnamedUse reports a list of an older version, which left the connection
// of Claude Code empty whatever it was.
func hasUnnamedUse(list []Use) bool {
	return slices.ContainsFunc(list, func(v Use) bool { return v.Connection == "" })
}

// loadUses takes them from the last scan, or from the requests where an older
// version did that scan.
func (s *Store) loadUses(ctx context.Context, last []Use) (uses, error) {
	if last == nil || hasUnnamedUse(last) {
		return connectionUses(ctx, s.db)
	}
	return usesOf(last), nil
}

// It goes from one connection to the next through the index ledger_use. To read
// the whole ledger would cost too much in each commit of a first reading.
const nextUseSQL = `SELECT client,connection,stamp FROM ledger WHERE client||'|'||connection>?
 ORDER BY client||'|'||connection,stamp DESC LIMIT 1`

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// connectionUses finds the latest request of each connection in the ledger.
func connectionUses(ctx context.Context, db rowQuerier) (uses, error) {
	u := uses{}
	var last string
	for {
		var client, connection string
		var stamp int64
		err := db.QueryRowContext(ctx, nextUseSQL, last).Scan(&client, &connection, &stamp)
		if errors.Is(err, sql.ErrNoRows) {
			return u, nil
		}
		if err != nil {
			return nil, err
		}
		u.note(client, connection, time.UnixMilli(stamp).UTC())
		last = client + "|" + connection
	}
}
