package index

import (
	"cmp"
	"context"
	"database/sql"
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

// extHint is a subscription that an adapter saw signs of.
type extHint struct {
	subscription  string
	last, scanned time.Time
}

// extensions adds the sources of the adapters to those of the last scan, and
// what the adapters found. Without an adapter it changes nothing. The registry
// has the last word on which adapters there are: the index only learns of a
// removal when the app next writes to it.
func (r *Report) extensions(ctx context.Context, tx *sql.Tx) error {
	rows, err := extSources(ctx, tx)
	if err != nil {
		return err
	}
	looks, err := extDiscoveries(ctx, tx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		r.Used = append(r.Used, row.diagnostics.Used...) // a sign, whatever became of the adapter
	}
	r.looks = slices.DeleteFunc(looks, func(d extDiscoveryRow) bool { return r.exts.gone(d.adapter) })
	r.lookedAt(slices.DeleteFunc(rows, func(row extSourceRow) bool { return row.status == extRemoved || r.exts.gone(row.adapter) }))
	return nil
}

// lookedAt adds what the adapters saw that there still are. To offer a quota is a
// sign of its subscription too.
func (r *Report) lookedAt(rows []extSourceRow) {
	last := map[string]extDiscoveryRow{}
	for _, d := range r.looks {
		last[d.adapter] = d
		for _, o := range d.found.Offers {
			r.hinted = append(r.hinted, extHint{subscription: o.Subscription, scanned: d.scanned})
		}
		for _, h := range d.found.Hints {
			r.hinted = append(r.hinted, extHint{h.Subscription, h.Last, d.scanned})
		}
	}
	for _, row := range rows {
		r.Sources = append(r.Sources, row.source(last[row.adapter]))
	}
}

// source shows a source of an adapter like any other. Where the adapter cannot
// even look, none of its sources is up to date.
func (row extSourceRow) source(look extDiscoveryRow) Source {
	s := Source{
		Adapter: row.adapter, Client: row.client, Profile: row.profile, ProfileName: cmp.Or(row.diagnostics.Name, row.profile),
		Status: row.status, LastSuccess: row.last, Configured: configuredBy(look.found, row.extSource),
	}
	if code := cmp.Or(row.code, look.code); code != "" && row.status != extDisabled {
		s.Status, s.Failed, s.Errors = extRestricted, 1, map[string]int{code: 1}
	}
	return s
}

func configuredBy(found adapter.DiscoveryResult, src extSource) []Connection {
	var out []Connection
	for _, c := range found.Connections {
		one := Connection{c.Connection, c.Model}
		if c.Client == src.client && (c.Profile == "" || c.Profile == src.profile) && !slices.Contains(out, one) {
			out = append(out, one)
		}
	}
	return out
}

// AdapterState is what the index knows of one adapter.
type AdapterState struct {
	Adapter      string                  `json:"adapter"`
	LastScan     time.Time               `json:"last_scan,omitzero"`
	LastError    string                  `json:"last_error,omitempty"`
	Discovered   adapter.DiscoveryCounts `json:"discovered"`
	Sources      []AdapterSource         `json:"sources"`
	Observations int                     `json:"quota_observations"`
	LocalQuota   []LocalQuotaState       `json:"local_quota,omitempty"` // read offline, with every scan

	look extDiscoveryRow
}

// AdapterSource is how one source of an adapter is doing.
type AdapterSource struct {
	Client     string          `json:"client"`
	Profile    string          `json:"profile"`
	Status     string          `json:"status"`
	LastSync   time.Time       `json:"last_sync,omitzero"`
	LastError  string          `json:"last_error,omitempty"`
	LastEvents int             `json:"last_events"`
	Gaps       map[string]int  `json:"gaps,omitempty"`
	Dropped    int             `json:"dropped_events,omitempty"` // handed over while it was off
	Mode       string          `json:"mode,omitempty"`
	Cursor     *adapter.Cursor `json:"cursor,omitempty"`
}

// AdapterStates tells how the adapters are doing, also those that are gone but
// whose usage is still here.
func (s *Store) AdapterStates(ctx context.Context) ([]AdapterState, error) {
	return readTx(ctx, s, func(tx *sql.Tx) ([]AdapterState, error) {
		rows, err := extSources(ctx, tx)
		if err != nil {
			return nil, err
		}
		looks, err := extDiscoveries(ctx, tx)
		if err != nil {
			return nil, err
		}
		out := statesOf(looks, rows)
		for i := range out {
			if err := out[i].complete(ctx, tx); err != nil {
				return nil, err
			}
		}
		return out, nil
	})
}

// statesOf puts together what is known of each adapter, in the order of their
// IDs.
func statesOf(looks []extDiscoveryRow, rows []extSourceRow) []AdapterState {
	states := map[string]*AdapterState{}
	of := func(id string) *AdapterState {
		if states[id] == nil {
			states[id] = &AdapterState{Adapter: id, Sources: []AdapterSource{}}
		}
		return states[id]
	}
	for _, d := range looks {
		one := of(d.adapter)
		one.LastScan, one.LastError, one.Discovered, one.look = d.scanned, d.code, d.found.Count(), d
	}
	for _, row := range rows {
		one := of(row.adapter)
		one.Sources = append(one.Sources, AdapterSource{
			Client: row.client, Profile: row.profile, Status: row.status, LastSync: row.last, LastError: row.code,
			LastEvents: row.diagnostics.Events, Gaps: row.diagnostics.allGaps(), Dropped: row.diagnostics.Dropped,
		})
	}
	out := make([]AdapterState, 0, len(states))
	for _, id := range slices.Sorted(maps.Keys(states)) {
		out = append(out, *states[id])
	}
	return out
}

func (a *AdapterState) complete(ctx context.Context, tx *sql.Tx) error {
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM ext_observations WHERE adapter=?", a.Adapter).Scan(&a.Observations); err != nil {
		return err
	}
	var err error
	if a.LocalQuota, err = localQuotaStates(ctx, tx, a.look); err != nil {
		return err
	}
	for i := range a.Sources {
		one := &a.Sources[i]
		c, err := readExtCursor(ctx, tx, extSource{a.Adapter, one.Client, one.Profile})
		if err != nil {
			return err
		}
		if c.mode != "" {
			one.Mode, one.Cursor = c.mode, &c.at
		}
	}
	return nil
}
