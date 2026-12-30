package pages

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// The order that the user gave the accounts. The window and the panel of the
// menu bar share it. Without one, the accounts stand by how urgent they are.

// accountKeyMost is how long a name in the order may be, in bytes. The ones
// that the index knows are shorter.
const accountKeyMost = 256

// AccountKey tells an account from all others.
type AccountKey struct {
	Subscription string `json:"subscription"`
	Account      string `json:"account"`
}

func (a pnAccount) key() AccountKey { return AccountKey{Subscription: a.sub, Account: a.id} }

func (k AccountKey) valid() bool { return validKeyPart(k.Subscription) && validKeyPart(k.Account) }

func validKeyPart(part string) bool {
	return part != "" && len(part) <= accountKeyMost && utf8.ValidString(part) && !strings.ContainsFunc(part, unicode.IsControl)
}

// CleanAccountKeys leaves out what names no account, and all but the first
// place of an account that has several.
func CleanAccountKeys(keys []AccountKey) []AccountKey {
	var out []AccountKey
	seen := map[AccountKey]bool{}
	for _, key := range keys {
		if key.valid() && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}

// accountOrderState is an order that never changes: another order is another
// one of these, which is how a view knows to draw itself anew.
type accountOrderState struct{ keys []AccountKey }

// AccountOrder is the order that the user chose, for every window that shows
// the accounts. None stands for the default one. It runs on the main thread.
type AccountOrder struct {
	state *ui.Signal[*accountOrderState]
	save  func([]AccountKey) error
}

// NewAccountOrder begins with the order that was kept last, and has save keep
// each new one. An order that cannot be kept is not taken.
func NewAccountOrder(initial []AccountKey, save func([]AccountKey) error) *AccountOrder {
	return &AccountOrder{state: ui.NewSignal(&accountOrderState{CleanAccountKeys(initial)}), save: save}
}

// snapshot is the order now. What reads it in a binding follows it.
func (o *AccountOrder) snapshot() *accountOrderState {
	if o == nil {
		return nil
	}
	return o.state.Get()
}

func (o *AccountOrder) now() []AccountKey {
	if o == nil {
		return nil
	}
	return o.state.Peek().keys
}

func (s *accountOrderState) list() []AccountKey {
	if s == nil {
		return nil
	}
	return s.keys
}

// Keys are the accounts in the order that the user chose, also those that no
// window shows now.
func (o *AccountOrder) Keys() []AccountKey { return slices.Clone(o.snapshot().list()) }

// HasCustom reports an order other than the default one.
func (o *AccountOrder) HasCustom() bool { return len(o.snapshot().list()) > 0 }

// Reorder moves one of the accounts that a window shows before another one of
// them, or to the end. allActive are all accounts with current readings, by
// urgency, of which the window may show only some.
func (o *AccountOrder) Reorder(allActive, visibleActive []AccountKey, from, insertBefore int) error {
	if o == nil {
		return nil
	}
	next, moved := MergeAccountOrder(o.now(), allActive, visibleActive, from, insertBefore)
	if !moved || slices.Equal(next, o.now()) {
		return nil
	}
	return o.take(next)
}

// Reset goes back to the default order.
func (o *AccountOrder) Reset() error {
	if len(o.now()) == 0 {
		return nil
	}
	return o.take(nil)
}

func (o *AccountOrder) take(next []AccountKey) error {
	if o.save != nil {
		if err := o.save(slices.Clone(next)); err != nil {
			return err
		}
	}
	o.state.Set(&accountOrderState{next})
	return nil
}

// MergeAccountOrder moves an account among the visible ones, which trade only
// the places that they have in the whole order. So the accounts that are out of
// sight, or whose readings are old, keep theirs. It reports whether anything
// moved.
func MergeAccountOrder(saved, allActive, visibleActive []AccountKey, from, insertBefore int) ([]AccountKey, bool) {
	if from < 0 || from >= len(visibleActive) || insertBefore < 0 || insertBefore > len(visibleActive) {
		return saved, false
	}
	moved := ui.MoveItems(visibleActive, []int{from}, insertBefore)
	if slices.Equal(moved, visibleActive) {
		return saved, false
	}
	working := CleanAccountKeys(saved)
	at := make(map[AccountKey]int, len(working))
	for i, key := range working {
		at[key] = i
	}
	for _, key := range slices.Concat(allActive, visibleActive) {
		if _, ok := at[key]; !ok {
			at[key] = len(working)
			working = append(working, key)
		}
	}
	places := make([]int, len(visibleActive))
	for i, key := range visibleActive {
		places[i] = at[key]
	}
	slices.Sort(places)
	for i, place := range places {
		working[place] = moved[i]
	}
	return working, true
}

// pnAllAccounts are the accounts of every subscription by urgency, whichever is
// picked.
func pnAllAccounts(v *Screen) []pnAccount {
	all := *v
	all.Select.Subscription, all.Select.Account = "", ""
	return pnAccounts(&all)
}

// pnAccountsWithOrder puts the accounts of pnAccounts in the user's order. One
// that is not in it comes after the others, and old readings stay at the end.
func pnAccountsWithOrder(v *Screen, order []AccountKey) []pnAccount {
	accounts := pnAccounts(v)
	if len(order) == 0 {
		return accounts
	}
	places := make(map[AccountKey]int, len(order))
	for i, key := range order {
		if _, twice := places[key]; !twice {
			places[key] = i
		}
	}
	place := func(a pnAccount) int {
		if a.old() {
			return len(order) + 1
		}
		if i, ok := places[a.key()]; ok {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(accounts, func(a, b pnAccount) int { return place(a) - place(b) })
	return accounts
}

// activeKeys are the accounts with a current reading.
func activeKeys(accounts []pnAccount) []AccountKey {
	var out []AccountKey
	for _, a := range accounts {
		if !a.old() {
			out = append(out, a.key())
		}
	}
	return out
}
