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

	"github.com/jinhuang712/tokenbit/internal/meter"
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
)

var signOrder = []string{signRecorded, signCheck, signReading, signUsage}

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

// find lists the subscriptions from what the index holds already.
func (r *Report) find(p meter.Preferences, now time.Time) {
	f := finder{now: now, subs: map[string]*Found{}}
	f.recorded(p)
	for _, v := range r.Quota {
		if v.Enabled {
			f.add(v.Subscription, signCheck, time.Time{})
		}
	}
	for _, v := range r.Windows {
		f.add(v.Subscription, signReading, v.AsOf)
	}
	for _, v := range r.Used {
		f.add(Candidate(v.Client, v.Connection), signUsage, v.Last)
	}
	r.Found = make([]Found, 0, len(f.subs))
	for _, one := range f.subs {
		slices.SortFunc(one.Signs, func(a, b string) int {
			return cmp.Compare(slices.Index(signOrder, a), slices.Index(signOrder, b))
		})
		r.Found = append(r.Found, *one)
	}
	slices.SortFunc(r.Found, func(a, b Found) int {
		return cmp.Or(cmp.Compare(candidateRank(a.Subscription), candidateRank(b.Subscription)), cmp.Compare(a.Subscription, b.Subscription))
	})
}

// candidateRank keeps the subscriptions in one order, whatever is found.
func candidateRank(subscription string) int {
	for i, c := range candidates {
		if c.subscription == subscription {
			return i
		}
	}
	return len(candidates)
}

type connectionKey struct{ client, connection string }

// uses remembers when each connection was last at work, so that no query has
// to look through the requests for it.
type uses map[connectionKey]time.Time

func (u *uses) note(client, connection string, at time.Time) {
	if *u == nil {
		*u = uses{}
	}
	key := connectionKey{client, connection}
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

// loadUses takes them from the last scan, or from the requests where an older
// version did that scan.
func (s *Store) loadUses(ctx context.Context, last []Use) (uses, error) {
	u := uses{}
	for _, v := range last {
		u.note(v.Client, v.Connection, v.Last)
	}
	if last != nil {
		return u, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT client,connection,max(stamp) FROM facts GROUP BY client,connection")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var client, connection string
		var stamp int64
		if err := rows.Scan(&client, &connection, &stamp); err != nil {
			return nil, err
		}
		u.note(client, connection, time.UnixMilli(stamp).UTC())
	}
	return u, rows.Err()
}
