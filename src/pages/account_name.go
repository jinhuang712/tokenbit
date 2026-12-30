package pages

import (
	"fmt"
	"slices"

	"github.com/jinhuang712/tokenbit/src/index"
)

// AccountName is how an account is called: by its alias, or by the start of its
// name.
func AccountName(id string, aliases map[string]string) string {
	switch id {
	case "", "unknown":
		return Say("未归属", "Unassigned")
	case "multiple":
		return Say("多个账号", "Several accounts")
	}
	name := aliases[id]
	if name == "" {
		return pnCut(id, 12)
	}
	for key, other := range aliases {
		if key != id && name == other {
			return pnCut(name, 8) + " · " + pnCut(id, 7)
		}
	}
	return pnCut(name, 16)
}

// accountLabels are the names of the accounts of one subscription, the same on
// every page.
type accountLabels struct {
	ids     []string // in the order of their numbers
	common  int      // how many of them every page knows
	aliases map[string]string
}

// accountNames numbers the accounts with a quota reading, then those with a
// billing day: every page knows these. The ones that only the usage in sight
// names come last, and move no other.
func (v *Screen) accountNames(sub string) accountLabels {
	n := accountLabels{aliases: v.Aliases}
	n.addWindows(v.Windows, sub)
	n.addReadings(v.Observations, sub)
	slices.Sort(n.ids)
	for _, a := range v.accountBills(sub) {
		n.add(a.account)
	}
	n.common = len(n.ids)
	if sub == v.Select.Subscription.One() {
		n.addExpected(v.Expected)
	}
	n.addLedger(v.Ledger, sub)
	return n
}

func (n *accountLabels) add(id string) {
	if !slices.Contains(n.ids, id) {
		n.ids = append(n.ids, id)
	}
}

func (n *accountLabels) addWindows(windows []Allowance, sub string) {
	for _, w := range windows {
		if w.Subscription == sub && w.read() {
			n.add(w.Account)
		}
	}
}

func (n *accountLabels) addReadings(readings []index.ObservationView, sub string) {
	for _, o := range readings {
		if o.Subscription == sub {
			n.add(o.Account)
		}
	}
}

func (n *accountLabels) addExpected(e *index.ExpectedValue) {
	if e == nil {
		return
	}
	for _, a := range e.Accounts {
		n.add(a.Account)
	}
}

func (n *accountLabels) addLedger(ledger []index.LedgerEntry, sub string) {
	for _, e := range ledger {
		if e.Subscription != sub {
			continue
		}
		n.addExpected(e.Value)
		for _, a := range e.Accounts {
			n.add(a.Account)
		}
	}
}

// of is the name of an account, never a part of its identifier.
func (n accountLabels) of(account string) string {
	if alias := n.aliases[account]; alias != "" {
		return alias
	}
	i := slices.Index(n.ids, account)
	if i < 0 {
		return Say("账号未知", "No account named")
	}
	return fmt.Sprintf(Say("账号 %d", "Account %d"), i+1)
}

// apart is the name where only several accounts need one.
func (n accountLabels) apart(account string) string {
	if n.aliases[account] == "" && len(n.ids) < 2 {
		return ""
	}
	return n.of(account)
}
