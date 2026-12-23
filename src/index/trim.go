package index

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
)

// Sorts lists the supported --sort orders. The first is the default.
var Sorts = []string{"recent", "tokens", "cost"}

// omit counts the rows that a list leaves out.
func (r *Report) omit(list string, n int) {
	if n <= 0 {
		return
	}
	if r.Omitted == nil {
		r.Omitted = map[string]int{}
	}
	r.Omitted[list] = n
}

// first keeps the first rows of a list that is already in its order. No limit
// keeps them all.
func first[T any](r *Report, list string, rows []T, limit int) []T {
	if limit <= 0 || len(rows) <= limit {
		return rows
	}
	r.omit(list, len(rows)-limit)
	return rows[:limit:limit]
}

// trim keeps an answer short enough for an agent to read. The totals still
// cover every row.
func (r *Report) trim(q Request) {
	if q.Desktop {
		return
	}
	if q.Command != "discover" {
		for i := range r.Sources {
			r.Sources[i].Configured = nil
		}
	}
	sortGroups(r.Sessions, q.Sort)
	sortGroups(r.Groups, q.Sort)
	r.Sessions = first(r, "sessions", r.Sessions, q.Limit)
	r.Groups = first(r, "groups", r.Groups, q.Limit)
	r.Routes = first(r, "routes", r.Routes, q.Limit)
	r.Rejections = first(r, "quota_rejections", r.Rejections, q.Limit)
	r.trimEconomics()
}

// trimEconomics leaves the segments of the quota pools to the answer about one
// subscription. For all of them they would be most of the text.
func (r *Report) trimEconomics() {
	if r.Economics == nil || r.Filter.Subscription != "" || r.Filter.Account != "" {
		return
	}
	left := 0
	for i := range r.Economics.Pools {
		left += len(r.Economics.Pools[i].Segments)
		r.Economics.Pools[i].Segments = nil
	}
	r.omit("segments", left)
	if len(r.Ledger) == 0 && !r.Filter.Inferred && r.Economics.Basis != "custom" {
		r.Hints = append(r.Hints, hintCompare)
	}
}

func sortGroups(rows []Group, order string) {
	switch order {
	case "tokens":
		slices.SortStableFunc(rows, func(a, b Group) int { return cmp.Compare(b.Total, a.Total) })
	case "cost":
		slices.SortStableFunc(rows, func(a, b Group) int { return cmp.Compare(b.Nano, a.Nano) })
	}
}

// trimEvents keeps the requests that come first in the order asked for, and
// returns them by time.
func (r *Report) trimEvents(q Request) {
	if q.Desktop || q.Limit <= 0 || len(r.Events) <= q.Limit {
		return
	}
	slices.SortStableFunc(r.Events, func(a, b Detail) int { return eventOrder(a, b, q.Sort) })
	r.Events = first(r, "events", r.Events, q.Limit)
	slices.SortStableFunc(r.Events, func(a, b Detail) int { return a.At.Compare(b.At) })
}

func eventOrder(a, b Detail, order string) int {
	switch order {
	case "tokens":
		return cmp.Compare(b.Total, a.Total)
	case "cost":
		return cmp.Compare(amount(b.Estimate), amount(a.Estimate))
	}
	return b.At.Compare(a.At)
}

func amount(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

const (
	hintInferred = "No request in this range has billing evidence for this subscription. --include-inferred also counts the requests whose client and connection point to it, as the desktop does."
	hintCompare  = "No subscription has confirmed billing evidence in this period. --include-inferred also compares those that the client and connection of a request point to, as the desktop does."
	hintNoMatch  = "No indexed request, at any date, matches --"
)

// explainNothing says why a query found no request, which a zero alone does not.
func (r *Report) explainNothing(ctx context.Context, tx *sql.Tx, q Request) error {
	if q.Desktop || r.Totals.Count > 0 || r.MetricState == "not_requested" {
		return nil
	}
	f := r.Filter
	if f.Subscription != "" && !f.Inferred && f.Account == "" && isCandidate(f.Subscription) {
		r.Hints = append(r.Hints, hintInferred)
		f.Subscription = ""
	}
	for _, one := range []struct {
		flag   string
		filter Filter
	}{
		{"subscription", Filter{Subscription: f.Subscription, Inferred: f.Inferred}}, {"client", Filter{Client: f.Client}},
		{"provider", Filter{Provider: f.Provider}}, {"model", Filter{Model: f.Model}}, {"project", Filter{Project: f.Project}},
		{"connection", Filter{Connection: f.Connection}}, {"account", Filter{Account: f.Account}},
		{"creator", Filter{Creator: f.Creator}}, {"profile", Filter{Profile: f.Profile}}, {"account-basis", Filter{AccountBasis: f.AccountBasis}},
	} {
		clause, args := one.filter.clause()
		if len(args) == 0 {
			continue
		}
		var found bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM ledger"+clause+")", args...).Scan(&found); err != nil {
			return err
		}
		if !found {
			r.Hints = append(r.Hints, hintNoMatch+one.flag+".")
		}
	}
	return nil
}

func isCandidate(subscription string) bool {
	for _, c := range candidates {
		if c.subscription == subscription {
			return true
		}
	}
	return false
}
