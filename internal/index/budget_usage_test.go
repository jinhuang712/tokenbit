package index

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func budgetFixture(t *testing.T, db *Store, f Filter) *budgetUsage {
	t.Helper()
	tx, err := db.db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	b, err := loadBudgetUsage(tx, f, f.From.UnixMilli(), f.From.Add(time.Hour).UnixMilli(), f.Until.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBudgetUsageBound(t *testing.T) {
	db := database(t)
	start, middle, end := instant, instant.Add(time.Hour), instant.Add(2*time.Hour)
	first := event("first", 100, 70)
	first.Profile, first.Account = "main", "personal"
	first.Output, first.Reasoning, first.Written, first.Total = 20, 10, 10, 120
	second := event("second", 200, 50)
	second.Client, second.At, second.Profile, second.Account, second.NoCache = "opencode", middle, "other", "personal", true
	third := event("third", 50, 5)
	third.At, third.Profile, third.Account, third.Model = middle, "main", "personal", "unpriced"

	p := meter.Preferences{}
	bind := func(e meter.Event, subscription, kind string) {
		p.Bindings = append(p.Bindings, meter.Binding{Client: e.Client, Connection: e.Connection, Profile: e.Profile,
			Session: e.Session, RequestAccount: e.Account, From: start.Add(-time.Hour), Subscription: subscription, Kind: kind})
	}
	bind(first, "claude", "included")
	bind(second, "claude", "included")
	events := []meter.Event{first, second, third}
	for _, v := range []struct {
		id, plan, kind, account string
		at                      time.Time
	}{
		{"too-early", "claude", "included", "personal", start.Add(-time.Millisecond)},
		{"too-late", "claude", "included", "personal", end},
		{"extra", "claude", "extra", "personal", start},
		{"free", "claude", "free", "personal", start},
		{"unknown", "claude", "unknown", "personal", start},
		{"api", "anthropic-api", "included", "personal", start},
		{"other-account", "claude", "included", "team", start},
		{"go", "opencode-go", "included", "personal", start},
	} {
		e := event(v.id, 999, 300)
		e.At, e.Profile, e.Session, e.Account = v.at, "main", v.id, v.account
		bind(e, v.plan, v.kind)
		events = append(events, e)
	}
	activity := first
	activity.ID, activity.NoUsage = "activity", true
	events = append(events, activity)
	if err := db.commit(t.Context(), []change{
		{key: "main", events: events},
		{key: "copy", events: []meter.Event{first, second}},
	}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}

	f := Filter{From: &start, Until: &end, Account: "personal", Subscription: "claude", Client: "codex", Model: "irrelevant", Profile: "irrelevant"}
	b := budgetFixture(t, db, f)
	scope := meter.Sample{Account: "personal", Subscription: "claude", Client: "claude", Pool: "claude"}
	usage := b.sum(scope, start, end)
	firstNano, _ := p.Estimate(first)
	want := Summary{Tokens: first.Tokens, Count: 3, Attributed: 370, Comparable: 2, Denominator: 150, Nano: *firstNano, Priced: 1}
	want.Input, want.Total, want.Cached = 350, 370, 75
	want.finish()
	if !reflect.DeepEqual(usage, want) {
		t.Fatalf("bound usage: %+v, want %+v", usage, want)
	}
	if got := b.sum(scope, start, middle); got.Total != 120 || got.Count != 1 {
		t.Fatalf("left slice: %+v", got)
	}
	if got := b.sum(scope, middle, end); got.Total != 250 || got.Count != 2 || got.Estimate != nil || got.Cached != 5 {
		t.Fatalf("right slice: %+v", got)
	}

	other := scope
	other.Account = "team"
	goPool := meter.Sample{Account: "personal", Subscription: "opencode-go", Client: "opencode", Pool: "go"}
	if b.sum(other, start, end).Count != 0 || b.sum(goPool, start, end).Count != 0 {
		t.Fatal("usage unexpectedly escaped account or subscription filter")
	}
	all := budgetFixture(t, db, Filter{From: &start, Until: &end})
	if all.sum(other, start, end).Total != 999 || all.sum(goPool, start, end).Total != 999 {
		t.Fatal("scope filters removed another account or subscription from an unfiltered load")
	}
	for _, test := range []meter.Sample{
		{Account: "personal", Subscription: "claude", Client: "claude", Pool: "fast"},
		{Account: "personal", Subscription: "claude", Client: "claude-desktop", Pool: "claude"},
		{Account: "personal", Subscription: "claude", Client: "claude", Pool: "claude", Origin: "claude_history"},
		{Account: "personal", Subscription: "google-ai-ultra", Client: "antigravity-cli", Pool: "gemini"},
	} {
		if got := all.sum(test, start, end); got != (Summary{}) {
			t.Fatalf("usage assigned to unsupported scope %+v: %+v", test, got)
		}
	}
}

func TestBudgetUsageCodexProxy(t *testing.T) {
	db := database(t)
	profile := t.TempDir()
	otherProfile := t.TempDir()
	roots := []Root{{Client: "codex", Path: profile}}
	profileConfig(t, db.dir, "codex", otherProfile, "extra")

	start, end := instant, instant.Add(time.Hour)
	creator := "creator"
	write := func(root, file, request, owner, provider, payer string, scoped bool, at time.Time) {
		t.Helper()
		data := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"creator_account_id":%q,"model_provider":%q,"account_scoped":%t}}`+"\n"+
			`{"type":"token_usage_record","timestamp":%q,"payload":{"response_id":%q,"billing_account_id":%q,"model":"gpt-5.5","usage":{"input_tokens":4,"cached_input_tokens":1,"output_tokens":1,"total_tokens":5}}}`+"\n",
			request, owner, provider, scoped, at.Format(time.RFC3339Nano), request, payer)
		writeProfileFixture(t, filepath.Join(root, "sessions", file+".jsonl"), data)
	}
	write(profile, "allowed", "allowed", creator, "openai", "", true, start)
	write(profile, "copy", "allowed", creator, "openai", "", true, start)
	write(profile, "default", "default", creator, "default", "", true, start.Add(time.Minute))
	write(profile, "unscoped", "unscoped", creator, "openai", "", false, start)
	write(profile, "other-route", "other-route", creator, "custom-api", "", true, start)
	write(profile, "no-route", "no-route", creator, "", "", true, start)
	write(profile, "other-owner", "other-owner", "other", "openai", "", true, start)
	write(profile, "other-payer", "other-payer", creator, "openai", "other", true, start)
	write(profile, "conflicting-route", "conflict", creator, "openai", "", true, start.Add(time.Minute))
	write(profile, "alternate-route", "conflict", creator, "custom-api", "", true, start)
	write(profile, "assigned-plan", "assigned-plan", creator, "openai", "", true, start)
	write(profile, "bound", "bound", creator, "openai", "", true, start)
	write(otherProfile, "profile-mismatch", "profile-mismatch", creator, "openai", "", true, start)
	write(profile, "cross-profile", "cross-profile", creator, "openai", "", true, start)
	write(otherProfile, "cross-profile", "cross-profile", creator, "openai", "", true, start)
	write(profile, "binding-conflict", "binding-conflict", creator, "openai", "", true, start)

	a := scanner{store: db, states: map[string]stream{}, notify: func() {}}
	if err := a.update(t.Context(), a.scan(roots), true); err != nil {
		t.Fatal(err)
	}
	account := meter.Hash(creator)
	id := a.status.Sources[0].Profile
	p := meter.Preferences{Bindings: []meter.Binding{
		{Client: "codex", Connection: "openai", Profile: id, Session: meter.Hash("assigned-plan"), From: start,
			Subscription: "openai-api", Kind: "included"},
		{Client: "codex", Connection: "openai", Profile: id, Session: meter.Hash("bound"), From: start,
			Target: account, Subscription: "chatgpt", Kind: "included"},
		{Client: "codex", Connection: "openai", Profile: id, Session: meter.Hash("binding-conflict"), From: start,
			Target: account, Subscription: "chatgpt", Kind: "included"},
		{Client: "codex", Connection: "openai", Profile: id, Session: meter.Hash("binding-conflict"), From: start,
			Target: "other", Subscription: "chatgpt", Kind: "included"},
	}}
	if err := db.commit(t.Context(), nil, a.status, p, true); err != nil {
		t.Fatal(err)
	}
	b := budgetFixture(t, db, Filter{Account: account, Subscription: "chatgpt", From: &start, Until: &end})
	scope := meter.Sample{Client: "codex", Pool: "codex", Subscription: "chatgpt", Account: account, Profile: id}
	if got := b.sum(scope, start, end); got.Count != 3 || got.Total != 15 || got.Attributed != 5 || got.Unattributed != 10 ||
		got.UnassignedRequests != 2 || got.Priced != 3 || got.CacheHit == nil || *got.CacheHit != .25 {
		t.Fatalf("bound and scoped usage: %+v", got)
	}
	scope.Profile = a.status.Sources[1].Profile
	if got := b.sum(scope, start, end); got.Count != 2 || got.Attributed != 5 || got.UnassignedRequests != 1 {
		t.Fatalf("alternate profile usage: %+v", got)
	}
	scope.Profile = ""
	if got := b.sum(scope, start, end); got.Count != 1 || got.Attributed != 5 || got.UnassignedRequests != 0 {
		t.Fatalf("usage without a profile: %+v", got)
	}
	if got := read(t, db, Filter{Account: account, Subscription: "chatgpt"}).Totals; got.Total != 5 || got.Count != 1 {
		t.Fatalf("proxy affected billing attribution: %+v", got)
	}
}

func TestBudgetBoundariesMatchLedger(t *testing.T) {
	db := database(t)
	start := instant
	end := start.Add(60 * time.Second)
	prefs := meter.Preferences{}
	var events []meter.Event
	for _, acct := range []string{"a", "b"} {
		prefs.Bindings = append(prefs.Bindings, meter.Binding{Client: "claude", Connection: "a", RequestAccount: acct, Kind: "included", Subscription: "claude", From: start})
		for i := 0; i < 180; i++ {
			e := event(fmt.Sprint(acct, i), int64(10+i), 5)
			e.At, e.Account = start.Add(time.Duration(i/3)*time.Second), acct
			if i%5 == 0 {
				e.NoCache = true
			}
			events = append(events, e)
		}
	}
	if err := db.commit(t.Context(), []change{{key: "file", events: events}}, Status{}, prefs, true); err != nil {
		t.Fatal(err)
	}
	tx, err := db.db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var points []time.Time
	var bounds []int64
	for _, second := range []int{0, 6, 12, 25, 26, 49, 60} {
		at := start.Add(time.Duration(second) * time.Second)
		points = append(points, at)
		bounds = append([]int64{at.UnixMilli(), at.UnixMilli()}, bounds...)
	}
	b, err := loadBudgetUsage(tx, Filter{From: &start, Until: &end}, bounds...)
	if err != nil {
		t.Fatal(err)
	}
	for _, acct := range []string{"a", "b"} {
		if count := len((*b)[budgetUsageKey{account: acct, subscription: "claude"}]); count != len(points)-1 {
			t.Fatalf("%d prefixes for %d intervals", count, len(points)-1)
		}
		scope := meter.Sample{Account: acct, Pool: "claude", Client: "claude", Subscription: "claude"}
		for i, from := range points {
			for _, until := range points[i+1:] {
				_, want, err := grouped(tx, Filter{Account: acct, From: &from, Until: &until})
				if err != nil {
					t.Fatal(err)
				}
				got := b.sum(scope, from, until)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("%v..%v: got %+v, want %+v", from, until, got, want)
				}
			}
		}
	}
}
