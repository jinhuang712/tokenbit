package meter

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const Unknown = "unknown"

func ValidAccount(id string) bool {
	return Label(id) != "" && !strings.Contains(id, "/") && id != Unknown && id != "multiple"
}

// ValidAlias accepts a short name. An address or a path is not one.
func ValidAlias(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.RuneCountInString(s) <= 48 && !strings.ContainsAny(s, "/\\@") && strings.IndexFunc(s, unicode.IsControl) < 0
}

// ValidName accepts a short name that somebody else than the owner chose. It is
// an alias in which every character shows. The owner's own aliases may hold the
// others, which some scripts and emoji need.
func ValidName(s string) bool { return ValidAlias(s) && !strings.ContainsFunc(s, hidden) }

// hidden reports a character that shows nothing, or that turns the text around
// it. With one of them a name can pass for another.
func hidden(r rune) bool {
	if unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
		return true
	}
	switch {
	case r == '\u034f', r == '\u115f', r == '\u1160', r == '\u2800', r == '\u3164', r == '\uffa0':
		return true
	case r >= '\ufe00' && r <= '\ufe0f', r >= '\U000e0100' && r <= '\U000e01ef':
		return true
	}
	return false
}

type Attribution struct {
	Account, AccountBasis     string
	Subscription, Kind, Basis string
}

// SameScope reports a rule for the same requests, over whatever time.
func (a Binding) SameScope(b Binding) bool {
	return a.Client == b.Client && a.Connection == b.Connection && a.Account == b.Account && a.Profile == b.Profile && a.Session == b.Session && a.Creator == b.Creator && a.RequestAccount == b.RequestAccount
}

func (b Binding) matches(e Event) bool {
	if b.Client != e.Client || b.Connection != e.Connection || e.At.Before(b.From) || !b.Until.IsZero() && !e.At.Before(b.Until) {
		return false
	}
	// Earlier rules had no profile selector. They never authorize another root.
	if b.Profile != "" && b.Profile != e.Profile || b.Profile == "" && e.ExtraProfile {
		return false
	}
	if b.Session != "" && b.Session != e.Session {
		return false
	}
	if b.Creator != "" && b.Creator != e.Creator && (b.Creator != Unknown || e.Creator != "") {
		return false
	}
	if b.RequestAccount != "" && b.RequestAccount != e.Account {
		return false
	}
	// A legacy account qualified a subscription by the session creator. Keep
	// those subscriptions, but never turn that selector into a billing identity.
	if b.Account != "" {
		selector := e.Account
		if e.Client == "codex" {
			selector = e.Creator
		}
		if b.Account != selector {
			return false
		}
	}
	return true
}

func (b Binding) priority() int {
	// Prefer a named response account over manual predicates. Session rules
	// override profile defaults. Equally specific conflicting rules fail closed.
	if b.Target == "" && b.RequestAccount == "" && b.Profile == "" {
		if b.Session != "" {
			return 3
		}
		if b.Account != "" {
			return 2
		}
		return 1
	}
	rank := 0
	if b.RequestAccount != "" {
		rank += 16
	}
	if b.Session != "" {
		rank += 8
	}
	if b.Creator != "" || b.Account != "" {
		rank += 2
	}
	if b.Profile != "" {
		rank += 4
	}
	return rank
}

func (p Preferences) Resolve(e Event) Attribution {
	a := Attribution{Account: Unknown, AccountBasis: "no_account_evidence", Subscription: Unknown, Kind: Unknown, Basis: "no_billing_evidence"}
	if e.AccountConflict {
		a.Basis = "conflicting_request_accounts"
		a.AccountBasis = a.Basis
		return a
	}
	if e.Account != "" {
		a.Account = e.Account
		a.AccountBasis = "request_account"
	} else if e.Creator != "" {
		a.AccountBasis = "creator_only"
	}
	best, found, conflict := p.bestBinding(e)
	if conflict {
		a.Basis = "conflicting_bindings"
		if e.Account == "" {
			a.AccountBasis = a.Basis
		}
		return a
	}
	if !found {
		return a
	}
	if best.Target != "" && e.Account == "" {
		a.Account = best.Target
		a.AccountBasis = bindingAccountBasis(best)
	}
	a.Subscription, a.Kind, a.Basis = best.Subscription, best.Kind, "local_binding"
	return a
}

func (p Preferences) bestBinding(e Event) (best Binding, found, conflict bool) {
	rank := -1
	for _, b := range p.Bindings {
		if !bindingApplies(b, e) {
			continue
		}
		r := b.priority()
		if r > rank {
			rank, best, found, conflict = r, b, true, false
			continue
		}
		if r == rank && bindingsConflict(best, b) {
			conflict = true
		}
	}
	return best, found, conflict
}

func bindingApplies(b Binding, e Event) bool {
	if !b.matches(e) {
		return false
	}
	// A timestamp-based mapping cannot claim another account's explicit charge.
	return e.Account == "" || b.Target == e.Account || b.RequestAccount == e.Account
}

func bindingsConflict(a, b Binding) bool {
	return a.Target != b.Target || a.Subscription != b.Subscription || a.Kind != b.Kind
}

func bindingAccountBasis(b Binding) string {
	switch {
	case b.Session != "":
		return "session_binding"
	case b.Creator != "" && b.Creator != Unknown:
		return "creator_binding"
	default:
		return "profile_binding"
	}
}
