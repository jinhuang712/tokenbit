package pages

// pnRank orders windows by how soon they limit work: exhausted, predicted
// exhaustion, other risk, known remaining, unknown.
func pnRank(a Allowance) int {
	if a.Stale {
		return 5
	}
	switch {
	case a.Remaining != nil && *a.Remaining <= 0:
		return 0
	case a.Risk && !a.Exhaust.IsZero():
		return 1
	case a.Risk:
		return 2
	case a.Remaining != nil:
		return 3
	}
	return 4
}

func pnBefore(a, b Allowance) bool {
	ra, rb := pnRank(a), pnRank(b)
	if ra != rb {
		return ra < rb
	}
	switch ra {
	case 0:
		return a.Reset.After(b.Reset)
	case 1:
		return a.Exhaust.Before(b.Exhaust)
	case 3:
		return *a.Remaining < *b.Remaining
	case 5:
		return a.AsOf.After(b.AsOf)
	}
	return false
}
