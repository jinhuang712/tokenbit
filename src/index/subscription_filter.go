package index

import (
	"slices"
	"strings"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// subscriptionList has the subscriptions that the filter picks, none for all.
func (f Filter) subscriptionList() []string {
	switch {
	case f.Subscription != "":
		return []string{f.Subscription}
	case f.Subscriptions != "":
		return strings.Split(f.Subscriptions, ",")
	}
	return nil
}

func (f Filter) hasSubscriptionFilter() bool { return f.Subscription != "" || f.Subscriptions != "" }

// matchesSubscription reports a subscription that the filter lets through.
func (f Filter) matchesSubscription(id string) bool {
	return !f.hasSubscriptionFilter() || slices.Contains(f.subscriptionList(), id)
}

// infers reports that open requests may count for the subscription that their
// client points to. Among several picked ones it has to be one of them.
func (f Filter) infers(candidate string) bool {
	return candidate != "" && (f.Subscriptions == "" || f.matchesSubscription(candidate))
}

// subscriptionClause matches the picked subscriptions in one condition, so that
// a request counts once, whichever of them it belongs to. It is empty for all.
// Each alternative stands on its own, as SQLite looks each up in an index then.
func (f Filter) subscriptionClause() (string, []any) {
	list := f.subscriptionList()
	if len(list) == 0 {
		return "", nil
	}
	if f.accounts == "" && !f.infersOpen() {
		return paidBy(list...)
	}
	var terms []string
	var args []any
	for _, id := range list {
		for _, part := range f.planParts(id) {
			terms, args = append(terms, "("+part.expr+")"), append(args, part.args...)
		}
	}
	return "(" + strings.Join(terms, " OR ") + ")", args
}

// infersOpen reports that open requests count for the plan that they point to.
func (f Filter) infersOpen() bool { return f.Inferred && f.Account == "" }

// planParts match the requests of one subscription, or of its picked accounts.
func (f Filter) planParts(id string) []sqlPart {
	expr, args := paidBy(id)
	parts := []sqlPart{{expr, args}}
	if f.infersOpen() {
		parts = append(parts, inferredParts(f.described(), id)...)
	}
	if own, picked := f.accountClause(id); own != "" {
		for i := range parts {
			parts[i].expr += " AND " + own
			parts[i].args = append(parts[i].args, picked...)
		}
	}
	return parts
}

// sqlPart is a condition with its values.
type sqlPart struct {
	expr string
	args []any
}

// paidBy matches the requests whose evidence names one of the subscriptions.
// They are few, and the index ledger_paid_by has just them.
func paidBy(list ...string) (string, []any) {
	expr, args := anyOf("subscription", list)
	if slices.Contains(list, "") || slices.Contains(list, "unknown") {
		return expr, args
	}
	return expr + " AND subscription NOT IN " + unknownNames, args
}

// inferredParts match the requests that nothing is known about but whose client
// and connection point to a subscription, for each of these. Conflicting
// evidence stays out.
func inferredParts(catalog meter.Catalog, subscription string) []sqlPart {
	// SQLite tests a request from left to right where it goes by time instead of
	// the index ledger_use, so what the index is for comes last.
	const open = "client=? AND subscription='unknown' AND binding='no_billing_evidence' AND account_basis NOT LIKE 'conflicting_%' AND " + ledgerRoute
	var parts []sqlPart
	for _, c := range catalog.SubscriptionConnections(subscription) {
		if c.Connection != "" {
			parts = append(parts, sqlPart{open + "=?", []any{c.Client, c.Client + "|" + c.Connection}})
			continue
		}
		one := sqlPart{open + ">=? AND " + ledgerRoute + "<?", []any{c.Client, c.Client + "|", c.Client + "}"}}
		if len(c.Except) > 0 {
			except, args := anyOf("connection", c.Except)
			one.expr, one.args = one.expr+" AND NOT "+except, append(one.args, args...)
		}
		parts = append(parts, one)
	}
	return parts
}

// ledgerRoute is what the index ledger_use is sorted by. "}" follows "|", so
// all connections of a client are between the two.
const ledgerRoute = "client||'|'||connection"

// anyOf matches an expression with one of the values.
func anyOf(expr string, values []string) (string, []any) {
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = v
	}
	if len(values) == 1 {
		return expr + "=?", args
	}
	return expr + " IN (?" + strings.Repeat(",?", len(values)-1) + ")", args
}
