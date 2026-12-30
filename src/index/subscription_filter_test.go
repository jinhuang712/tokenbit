package index

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

const everyPlan = "chatgpt,claude,google-ai-ultra,opencode-go"

func TestSubscriptionFilterMatches(t *testing.T) {
	for _, c := range []struct {
		filter Filter
		list   []string
		in     []string
		out    []string
	}{
		{Filter{}, nil, []string{"claude", "unknown", ""}, nil},
		{Filter{Subscription: "claude"}, []string{"claude"}, []string{"claude"}, []string{"chatgpt", ""}},
		{Filter{Subscriptions: "chatgpt,claude"}, []string{"chatgpt", "claude"}, []string{"chatgpt", "claude"}, []string{"opencode-go", "chat", "chatgpt,claude", ""}},
	} {
		if got := c.filter.subscriptionList(); !slices.Equal(got, c.list) || c.filter.hasSubscriptionFilter() != (c.list != nil) {
			t.Errorf("%+v picks %q", c.filter, got)
		}
		for _, id := range c.in {
			if !c.filter.matchesSubscription(id) {
				t.Errorf("%+v leaves out %q", c.filter, id)
			}
		}
		for _, id := range c.out {
			if c.filter.matchesSubscription(id) {
				t.Errorf("%+v lets %q through", c.filter, id)
			}
		}
	}
	sameA, sameB := Filter{Subscriptions: "a,b"}, Filter{Subscriptions: "a,b"}
	if sameA != sameB {
		t.Error("filters cannot be compared any more")
	}
	if out, err := json.Marshal(Filter{Subscriptions: "a,b"}); err != nil || string(out) != "{}" {
		t.Errorf("the answers of the commands have another form: %s %v", out, err)
	}
}

// plansFixture has open requests that point to each plan, one that is confirmed
// for Claude, one of the same client that is confirmed elsewhere, and two that
// belong to no plan.
func plansFixture(t *testing.T) *Store {
	t.Helper()
	db := database(t)
	const day = 24 * time.Hour
	used := func(id, client, connection string, at time.Time, tokens int64) meter.Event {
		e := event(id, tokens, 0)
		e.Client, e.Connection, e.At, e.Session = client, connection, at, id
		return e
	}
	disputed := used("disputed", "claude", "default", instant, 1000)
	disputed.AccountConflict = true
	p := meter.Preferences{
		Bindings: []meter.Binding{
			{Client: "claude", Connection: "team", From: instant.Add(-9 * day), Subscription: "claude", Kind: "included"},
			{Client: "claude", Connection: "metered", From: instant.Add(-9 * day), Subscription: "api", Kind: "extra"},
		},
		Payments: []meter.Payment{
			{Subscription: "claude", Kind: "subscription", At: instant, Cents: 10_000},
			{Subscription: "chatgpt", Kind: "subscription", At: instant, Cents: 2000},
			{Subscription: "opencode-go", Kind: "extra", At: instant, Cents: 700},
		},
	}
	events := []meter.Event{
		used("open", "claude", "default", instant, 1), used("confirmed", "claude", "team", instant, 2),
		used("elsewhere", "claude", "metered", instant, 4), used("codex", "codex", "openai", instant, 8),
		used("agy", "antigravity", "x", instant, 16), used("go", "opencode", "opencode-go", instant, 32),
		used("direct", "opencode", "anthropic", instant, 64), disputed,
	}
	if err := db.commit(t.Context(), []change{{key: "s", events: events}}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	return db
}

// Each request has its own power of two, so a sum tells which ones it is of.
func TestSeveralSubscriptionsCountEachRequestOnce(t *testing.T) {
	db := plansFixture(t)
	for _, c := range []struct {
		picked         string
		inferred       bool
		requests, open int64
		tokens         int64
	}{
		{"chatgpt,claude", true, 3, 2, 1 + 2 + 8},
		{"claude,chatgpt", true, 3, 2, 1 + 2 + 8},
		{"claude,claude", true, 2, 1, 1 + 2},
		{"api,chatgpt", true, 2, 1, 4 + 8}, // nothing open points to the first
		{"google-ai-ultra,opencode-go", true, 2, 2, 16 + 32},
		{everyPlan, true, 5, 4, 1 + 2 + 8 + 16 + 32},
		{"chatgpt,claude", false, 1, 0, 2},
		{"chatgpt,opencode-go", false, 0, 0, 0},
	} {
		got := read(t, db, Filter{Subscriptions: c.picked, Inferred: c.inferred, Group: "session"})
		if s := got.Totals; s.Count != c.requests || s.Unassigned != c.open || s.Total != c.tokens || int64(len(got.Sessions)) != c.requests {
			t.Errorf("%s, inferred %v: %d requests, %d open, %d tokens in %d sessions", c.picked, c.inferred, s.Count, s.Unassigned, s.Total, len(got.Sessions))
		}
		if got.Omitted != nil {
			t.Error(got.Omitted)
		}
	}
	// All the plans together still are not everything there is.
	if all := read(t, db, Filter{}).Totals; all.Count != 8 || all.Total != 1127 {
		t.Errorf("without a filter there are %d requests with %d tokens", all.Count, all.Total)
	}
	// An account needs evidence, as with a single subscription.
	if got := read(t, db, Filter{Subscriptions: "chatgpt,claude", Inferred: true, Account: "someone"}).Totals; got.Count != 0 {
		t.Error("counted open requests for an account", got.Count)
	}
}

func TestDesktopPagesFollowSeveralSubscriptions(t *testing.T) {
	db := plansFixture(t)
	from, until := instant.Truncate(24*time.Hour), instant.Truncate(24*time.Hour).Add(24*time.Hour)
	f := Filter{From: &from, Until: &until, Subscriptions: "chatgpt,claude", Inferred: true}
	for _, command := range []string{"overview", "models"} {
		q := Request{Command: command, Filter: f, Desktop: true, Speeds: true, Now: instant.Add(time.Hour)}
		if command == "models" {
			q.Group = "model"
		}
		r, err := db.Query(t.Context(), q)
		if err != nil {
			t.Fatal(command, err)
		}
		days := map[string]int64{}
		for _, d := range r.Days { // of all time, where the table of the trend would do without a filter
			days[d.Client] += d.Total
		}
		if len(days) != 2 || days["claude"] != 3 || days["codex"] != 8 || r.Totals.Total != 11 {
			t.Errorf("%s: %v, %d tokens", command, days, r.Totals.Total)
		}
		if r.Expected != nil {
			t.Error(command, "values one subscription where several are picked")
		}
		if command == "models" && (len(r.ModelDays) != 1 || r.ModelDays[0].Total != 11 || len(r.Models) != 1) {
			t.Errorf("%+v %+v", r.ModelDays, r.Models)
		}
	}
}

func TestTheTrendTableKnowsNoSubscriptions(t *testing.T) {
	at := instant.Truncate(time.Hour)
	until := at.Add(time.Hour)
	for f, want := range map[Filter]bool{
		{From: &at, Until: &until}:                                  true,
		{From: &at, Until: &until, Subscription: "claude"}:          false,
		{From: &at, Until: &until, Subscriptions: "chatgpt,claude"}: false,
	} {
		if canUseTrendTable(f) != want {
			t.Errorf("%+v", f)
		}
	}
}

func TestPaymentsFollowSeveralSubscriptions(t *testing.T) {
	db := plansFixture(t)
	for picked, want := range map[string][3]float64{ // payments, paid, extra
		"":                   {3, 120, 7},
		"chatgpt,claude":     {2, 120, 0},
		"claude,opencode-go": {2, 100, 7},
		"google-ai-ultra,x":  {0, 0, 0},
	} {
		r := read(t, db, Filter{Subscriptions: picked, Inferred: picked != ""})
		if got := [3]float64{float64(len(r.Payments)), amount(r.Paid), amount(r.Extra)}; got != want {
			t.Errorf("%q: %v, want %v", picked, got, want)
		}
	}
	if paymentMatchesFilter(meter.Payment{Subscription: "claude", At: instant}, Filter{Subscriptions: "chatgpt,opencode-go"}) {
		t.Error("a payment of another plan")
	}
}

func TestRefusalsFollowSeveralSubscriptions(t *testing.T) {
	hit := []meter.LimitRejection{{Client: "claude", AsOf: instant}}
	for f, want := range map[Filter]int{
		{}: 1, {Subscription: "claude"}: 1, {Subscription: "chatgpt"}: 0,
		{Subscriptions: "chatgpt,claude"}: 1, {Subscriptions: "chatgpt,opencode-go"}: 0,
		{Subscriptions: "chatgpt,claude-team"}: 0,
	} {
		r := Report{Filter: f}
		if r.collectRejections(hit, instant); len(r.Rejections) != want {
			t.Errorf("%+v has %d refusals", f, len(r.Rejections))
		}
	}
}

func TestWeeklyFollowsSeveralSubscriptions(t *testing.T) {
	db, monday := weekFixture(t)
	until := monday.Add(36 * time.Hour)
	week := func(picked string) (*Weekly, []string) {
		t.Helper()
		q := Request{Command: "report", Desktop: true, Now: until, From: &monday, Until: &until, Subscriptions: picked, Inferred: true}
		r, err := db.Query(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		var subs []string
		for _, s := range r.Weekly.Subscriptions {
			subs = append(subs, s.Subscription)
		}
		return r.Weekly, subs
	}
	w, subs := week("chatgpt,claude")
	if !slices.Equal(subs, []string{"claude", "chatgpt"}) || len(w.Models) != 1 {
		t.Fatalf("%q %+v", subs, w.Models)
	}
	wantChange(t, "both", w.Models[0].Tokens, 4000, 8000)
	wantChange(t, "quota", w.Quota, 64, 12)
	wantChange(t, "refusals", w.Refusals, 2, 1)
	// The readings of the fixture are of ChatGPT, its refusals of Claude.
	if w, subs = week("claude,opencode-go"); !slices.Equal(subs, []string{"claude"}) || w.Quota != (Change{}) || w.Refusals == (Change{}) {
		t.Errorf("%q %+v", subs, w)
	}
	if w, subs = week("chatgpt,google-ai-ultra"); !slices.Equal(subs, []string{"chatgpt"}) || w.Quota == (Change{}) || w.Refusals != (Change{}) {
		t.Errorf("%q %+v", subs, w)
	}
	// Open requests stay open where the plan that they point to is not picked.
	if _, subs = week("claude,unknown"); !slices.Equal(subs, []string{"claude", "unknown"}) {
		t.Errorf("%q", subs)
	}
}

func TestTheSidebarSeesTheWindowsOfEveryPlan(t *testing.T) {
	db := database(t)
	used := 40.0
	var windows []meter.Sample
	for _, sub := range []string{"chatgpt", "claude", "opencode-go"} {
		windows = append(windows, meter.Sample{Origin: "codex_log", Client: "codex", Subscription: sub, Account: "of-" + sub, Pool: sub, Minutes: weekMinutes, AsOf: instant, Reset: instant.Add(time.Hour), Used: &used})
	}
	save(t, db, change{key: "w", windows: windows})
	for desktop, want := range map[bool]int{true: 3, false: 2} {
		r, err := db.Query(t.Context(), Request{Command: "windows", Desktop: desktop, Now: instant.Add(time.Minute), Subscriptions: "chatgpt,claude"})
		if err != nil || len(r.Windows) != want {
			t.Errorf("desktop %v: %d windows, %v", desktop, len(r.Windows), err)
		}
	}
}

// A billing cycle is of one subscription or of all of them.
func TestEconomicsRefusesSeveralSubscriptions(t *testing.T) {
	db := plansFixture(t)
	if _, err := db.Query(t.Context(), Request{Command: "economics", Now: instant, Subscriptions: "chatgpt,claude"}); !errors.Is(err, ErrFilter) {
		t.Error("the filter was left out without a word:", err)
	}
}
