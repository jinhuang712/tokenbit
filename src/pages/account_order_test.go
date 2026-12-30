package pages

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// chat are accounts of one subscription.
func chat(names ...string) []AccountKey {
	var out []AccountKey
	for _, name := range names {
		out = append(out, AccountKey{Subscription: "chatgpt", Account: name})
	}
	return out
}

func idsOf(accounts []pnAccount) string {
	var out []string
	for _, a := range accounts {
		out = append(out, a.id)
	}
	return strings.Join(out, " ")
}

func namesOf(keys []AccountKey) string {
	var out []string
	for _, key := range keys {
		out = append(out, key.Account)
	}
	return strings.Join(out, " ")
}

// lefts is a screen with an account for each letter, less left in each than in
// the one after it.
func lefts(names string) *Screen {
	v := &Screen{Now: overviewNow}
	for i, name := range strings.Fields(names) {
		v.Windows = append(v.Windows, left("codex", "chatgpt", name, 10080, float64(10+5*i)))
	}
	return v
}

func (v *Screen) aged(name string, age time.Duration) *Screen {
	for i, w := range v.Windows {
		if w.Account == name {
			v.Windows[i] = stale(w, age)
		}
	}
	return v
}

func TestAccountsStandInTheOrderOfTheUser(t *testing.T) {
	for name, c := range map[string]struct {
		v     *Screen
		order []AccountKey
		want  string
	}{
		"without an order":             {lefts("a b c d"), nil, "a b c d"},
		"in that order":                {lefts("a b c d"), chat("d", "b", "a", "c"), "d b a c"},
		"new ones by urgency":          {lefts("a b c d"), chat("d", "b"), "d b a c"},
		"old ones last, newest first":  {lefts("a b c d").aged("a", 5*time.Hour).aged("c", 3*time.Hour), chat("a", "c", "d", "b"), "d b c a"},
		"one that is not there":        {lefts("a b c"), chat("c", "gone", "a"), "c a b"},
		"one that is there twice":      {lefts("a b c"), chat("c", "a", "c"), "c a b"},
		"the same name somewhere else": {lefts("a b"), []AccountKey{{"claude", "b"}, {"chatgpt", "a"}}, "a b"},
	} {
		if got := idsOf(pnAccountsWithOrder(c.v, c.order)); got != c.want {
			t.Errorf("%s: %s, not %s", name, got, c.want)
		}
	}
}

// An account whose readings are old keeps its place in the order until it is
// read again, whatever is moved meanwhile.
func TestAnAccountComesBackToItsPlace(t *testing.T) {
	order := NewAccountOrder(chat("d", "c", "b", "a"), nil)
	away := lefts("a b c d").aged("c", time.Hour)
	if got := idsOf(pnAccountsWithOrder(away, order.Keys())); got != "d b a c" {
		t.Fatal(got)
	}
	active := chat("d", "b", "a")
	if err := order.Reorder(activeKeys(pnAllAccounts(away)), active, 2, 0); err != nil {
		t.Fatal(err)
	}
	if got := namesOf(order.Keys()); got != "a c d b" {
		t.Fatal("the old account lost its place:", got)
	}
	if got := idsOf(pnAccountsWithOrder(lefts("a b c d"), order.Keys())); got != "a c d b" {
		t.Error("the account does not come back:", got)
	}
}

func TestAccountsWithOtherReadingsAreOrderedToo(t *testing.T) {
	reading := func(account string, percent float64) index.ObservationView {
		return index.ObservationView{
			Client: "ext.acme.app", Subscription: "ext.acme.pro", Account: account, Kind: meter.ObservationBudget,
			AsOf: overviewNow.Add(-time.Minute), UsedPercent: &percent,
		}
	}
	v := lefts("a b")
	v.Observations = []index.ObservationView{reading("one", 30), reading("two", 20)}
	if n := len(activeKeys(pnAllAccounts(v))); n != 4 {
		t.Fatal(n, "accounts")
	}
	order := []AccountKey{{"ext.acme.pro", "two"}, {"chatgpt", "b"}, {"ext.acme.pro", "one"}}
	if got := idsOf(pnAccountsWithOrder(v, order)); got != "two b one a" {
		t.Error(got)
	}
}

func TestTheOrderLeavesTheNumbersOfTheAccounts(t *testing.T) {
	v := lefts("a b c")
	names := map[string]string{}
	for _, a := range pnAccounts(v) {
		names[a.id] = a.name
	}
	for _, a := range pnAccountsWithOrder(v, chat("c", "a", "b")) {
		if a.name == "" || a.name != names[a.id] {
			t.Errorf("%s is called %q, not %q", a.id, a.name, names[a.id])
		}
	}
}

func TestMergeAccountOrder(t *testing.T) {
	for name, c := range map[string]struct {
		saved, all, visible string
		from, to            int
		want                string
		moved               bool
	}{
		"the first drag among some":      {"", "a b c d e", "b d", 0, 2, "a d c b e", true},
		"up":                             {"", "a b c", "a b c", 2, 0, "c a b", true},
		"down":                           {"", "a b c", "a b c", 0, 2, "b a c", true},
		"to the end":                     {"", "a b c", "a b c", 0, 3, "b c a", true},
		"where it is":                    {"b a", "a b", "b a", 0, 0, "b a", false},
		"right after itself":             {"b a", "a b", "b a", 0, 1, "b a", false},
		"around old ones":                {"x b y a", "a b", "b a", 1, 0, "x a y b", true},
		"around hidden ones":             {"c h b a", "a b c h", "c b a", 2, 0, "a h c b", true},
		"with a new one":                 {"c a", "n a c", "c a n", 2, 0, "n c a", true},
		"with one that is only in sight": {"", "a b", "a b z", 2, 0, "z a b", true},
		"twice in the file":              {"b a b", "a b", "b a", 1, 0, "a b", true},
		"none":                           {"a b", "a b", "a b", -1, 0, "a b", false},
		"past the end":                   {"a b", "a b", "a b", 2, 0, "a b", false},
		"before the start":               {"a b", "a b", "a b", 0, -1, "a b", false},
		"to nowhere":                     {"a b", "a b", "a b", 0, 3, "a b", false},
	} {
		saved, all, visible := chat(strings.Fields(c.saved)...), chat(strings.Fields(c.all)...), chat(strings.Fields(c.visible)...)
		was := [][]AccountKey{slices.Clone(saved), slices.Clone(all), slices.Clone(visible)}
		got, moved := MergeAccountOrder(saved, all, visible, c.from, c.to)
		if namesOf(got) != c.want || moved != c.moved {
			t.Errorf("%s: %s, %v", name, namesOf(got), moved)
		}
		for i, now := range [][]AccountKey{saved, all, visible} {
			if !slices.Equal(now, was[i]) {
				t.Errorf("%s: changed what it was given", name)
			}
		}
	}
}

func TestOnlyNamesOfAccountsAreKept(t *testing.T) {
	long := strings.Repeat("x", accountKeyMost)
	got := CleanAccountKeys([]AccountKey{
		{"chatgpt", "b"}, {"", "a"}, {"chatgpt", ""}, {"chatgpt", "a\n"}, {"chat\x00gpt", "a"}, {"chatgpt", "\xff"},
		{"chatgpt", long + "x"}, {"chatgpt", "b"}, {"claude", "b"}, {"chatgpt", long}, {"chatgpt", "名字"},
	})
	want := []AccountKey{{"chatgpt", "b"}, {"claude", "b"}, {"chatgpt", long}, {"chatgpt", "名字"}}
	if !slices.Equal(got, want) {
		t.Error(got)
	}
	if keys := NewAccountOrder(append(chat("a", "a"), AccountKey{}), nil).Keys(); namesOf(keys) != "a" {
		t.Error(keys)
	}
}

func TestAnOrderIsSavedBeforeItShows(t *testing.T) {
	var saved []string
	var fails error
	order := NewAccountOrder(nil, func(keys []AccountKey) error {
		if fails != nil {
			return fails
		}
		saved = append(saved, namesOf(keys))
		return nil
	})
	all := chat("a", "b", "c")
	if order.HasCustom() || len(order.Keys()) != 0 {
		t.Fatal("begins with an order")
	}
	step := func(err error, want string, saves int) {
		t.Helper()
		if !errors.Is(err, fails) || namesOf(order.Keys()) != want || order.HasCustom() != (want != "") || len(saved) != saves {
			t.Fatalf("%v: %q after the saves %q", err, namesOf(order.Keys()), saved)
		}
	}
	step(order.Reset(), "", 0) // nothing to go back from
	step(order.Reorder(all, all, 1, 1), "", 0)
	step(order.Reorder(all, all, 1, 2), "", 0)
	step(order.Reorder(all, all, 2, 0), "c a b", 1)
	was := order.snapshot()
	fails = errors.New("the disk is full")
	step(order.Reorder(all, chat("c", "a", "b"), 0, 3), "c a b", 1)
	step(order.Reset(), "c a b", 1)
	if order.snapshot() != was {
		t.Error("another order shows, though it was not saved")
	}
	fails = nil
	order.Keys()[0] = AccountKey{} // a copy
	step(order.Reset(), "", 2)
	if saved[1] != "" {
		t.Error("the default order is saved as", saved[1])
	}
}

func TestWithoutAnOrderNothingHappens(t *testing.T) {
	var order *AccountOrder
	if order.HasCustom() || order.Keys() != nil || order.Reset() != nil || order.Reorder(chat("a", "b"), chat("a", "b"), 0, 2) != nil {
		t.Error("no order does something")
	}
}

func TestTheDefaultOrderIsOfEverySubscription(t *testing.T) {
	v := lefts("a b")
	v.Windows = append(v.Windows, left("claude", "claude", "me", 10080, 12))
	v.Select.Subscription = "claude"
	if got := idsOf(pnAllAccounts(v)); got != "a me b" || v.Select.Subscription != "claude" || idsOf(pnAccounts(v)) != "me" {
		t.Error(got)
	}
}
