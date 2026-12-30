package index

import (
	"cmp"
	"context"
	"database/sql"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// ObservationView is the latest reading of a quota that is no window of time:
// what is left of money that was paid in, what is used of a budget, or how many
// things there are to use one by one.
type ObservationView struct {
	Kind         meter.ObservationKind `json:"kind"`
	Adapter      string                `json:"adapter"`
	Client       string                `json:"client"`
	Profile      string                `json:"profile,omitempty"`
	Account      string                `json:"account"`
	Subscription string                `json:"subscription"`
	Pool         string                `json:"pool"`
	Label        string                `json:"label,omitempty"`
	Origin       string                `json:"origin,omitempty"`
	AsOf         time.Time             `json:"as_of"`
	Reset        time.Time             `json:"resets_at,omitzero"`
	Minutes      int64                 `json:"window_minutes,omitempty"`
	Stale        bool                  `json:"stale"`
	Reason       string                `json:"status,omitempty"` // why it is stale

	Currency        string   `json:"currency,omitempty"`
	RemainingAmount *float64 `json:"remaining_amount,omitempty"`
	TotalAmount     *float64 `json:"total_amount,omitempty"`
	UsedAmount      *float64 `json:"used_amount,omitempty"`
	LimitAmount     *float64 `json:"limit_amount,omitempty"`
	UsedPercent     *float64 `json:"used_percent,omitempty"`

	Available *int        `json:"available,omitempty"`
	ResetType string      `json:"reset_type,omitempty"`
	Expiries  []time.Time `json:"expiries,omitempty"`
}

// observations adds the best reading of each quota that is no window. Those are
// with the windows already. A quota that nobody has seen for as long as a sign of
// a subscription counts has gone, or has another name.
func (r *Report) observations(ctx context.Context, tx *sql.Tx, q Request) error {
	// SQLite takes the other columns from the row that has the maximum.
	list, err := readObservations(ctx, tx, "SELECT data,max(as_of) FROM ext_observations WHERE kind<>? AND as_of BETWEEN ? AND ? GROUP BY group_key",
		string(meter.ObservationWindow), q.Now.Add(-signLife).UnixMilli(), q.Now.Add(maxExtAhead).UnixMilli())
	if err != nil {
		return err
	}
	best := map[string]ObservationView{}
	for _, o := range list {
		if !o.Valid() || !q.Desktop && !shows(r.Filter, o) {
			continue
		}
		v := r.viewReading(o, q.Now)
		if before, known := best[v.quota()]; !known || v.better(before) {
			best[v.quota()] = v
		}
	}
	r.Observations = slices.SortedFunc(maps.Values(best), readingOrder)
	return nil
}

// quota names what a reading is of, whichever client or login it was read with.
func (v ObservationView) quota() string {
	return strings.Join([]string{string(v.Kind), v.Adapter, v.Subscription, v.Account, v.Pool, v.Currency, v.ResetType, strconv.FormatInt(v.Minutes, 10)}, "|")
}

// better reports a reading to show instead of another one of the same quota: one
// that still holds, and then the later one.
func (v ObservationView) better(other ObservationView) bool {
	if v.Stale != other.Stale {
		return other.Stale
	}
	if !v.AsOf.Equal(other.AsOf) {
		return v.AsOf.After(other.AsOf)
	}
	return v.Origin < other.Origin
}

func shows(f Filter, o meter.Observation) bool {
	fits := func(want, is string) bool { return want == "" || want == is }
	return fits(f.Subscription, o.Subscription) && fits(f.Client, o.Client) && fits(f.Account, o.Account) && fits(f.Profile, o.Profile)
}

func readingOrder(a, b ObservationView) int {
	return cmp.Or(
		cmp.Compare(a.Subscription, b.Subscription), cmp.Compare(a.Account, b.Account), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Pool, b.Pool),
		cmp.Compare(a.Currency, b.Currency), cmp.Compare(a.ResetType, b.ResetType), cmp.Compare(a.Minutes, b.Minutes),
		cmp.Compare(a.Client, b.Client), cmp.Compare(a.Profile, b.Profile),
	)
}

// viewReading says what a reading is still good for. One that a clock ahead of
// this one took is of now.
func (r *Report) viewReading(o meter.Observation, now time.Time) ObservationView {
	timely := o
	if timely.AsOf.After(now) {
		timely.AsOf = now
	}
	v := ObservationView{
		Kind: o.Kind, Adapter: o.Adapter, Client: o.Client, Profile: o.Profile, Account: o.Account, Subscription: o.Subscription, Pool: o.Pool, Label: o.Label,
		Origin: o.Origin, AsOf: o.AsOf, Reset: o.Reset, Minutes: o.Minutes, Currency: o.Currency, RemainingAmount: o.Remaining, TotalAmount: o.TotalAmount,
		UsedAmount: o.UsedAmount, LimitAmount: o.LimitAmount, UsedPercent: o.UsedShare(), Available: o.Available, ResetType: o.ResetType, Expiries: o.Expiries,
	}
	sample, file := readingOf(o)
	if v.Reason = r.unavailable(sample, file, now); v.Reason == "" && !timely.Fresh(now) {
		v.Reason = "expired"
	}
	v.Stale = v.Reason != ""
	return v
}

// readingOf says whose a reading is, as it would be said of a window, and which
// check it came from, if any.
func readingOf(o meter.Observation) (meter.Sample, string) {
	src := quota.Source{Adapter: o.Adapter, Client: o.Client, Profile: o.Profile, Account: o.Account, Subscription: o.Subscription}
	file := extSource{o.Adapter, o.Client, o.Profile}.windows()
	if o.Origin == src.Origin() {
		file = quotaFile(src)
	}
	return meter.Sample{Client: o.Client, Profile: o.Profile, Subscription: o.Subscription, Account: o.Account, Origin: o.Origin, AsOf: o.AsOf}, file
}
