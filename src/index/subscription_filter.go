package index

import (
	"slices"
	"strings"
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
func (f Filter) subscriptionClause() (string, []any) {
	list := f.subscriptionList()
	if len(list) == 0 {
		return "", nil
	}
	inferred := f.Inferred && f.Account == ""
	if !inferred && f.accounts == "" {
		return anyOf("subscription", list)
	}
	var terms []string
	var args []any
	catalog := f.described()
	for _, id := range list {
		expr, more := "subscription=?", []any{id}
		if inferred {
			expr, more = inferredClause(catalog, id)
		}
		if own, picked := f.accountClause(id); own != "" {
			expr, more = "("+expr+" AND "+own+")", append(more, picked...)
		}
		terms, args = append(terms, expr), append(args, more...)
	}
	if len(terms) == 1 {
		return terms[0], args
	}
	return "(" + strings.Join(terms, " OR ") + ")", args
}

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
