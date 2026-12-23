package index

import (
	"testing"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// A machine without any binding still has to answer what a subscription used.
func TestInferredSubscription(t *testing.T) {
	db := database(t)
	used := func(id, client, connection string, input int64) meter.Event {
		e := event(id, input, 0)
		e.Client, e.Connection = client, connection
		return e
	}
	direct := used("direct", "opencode", "anthropic", 7)
	disputed := used("disputed", "claude", "default", 1000)
	disputed.AccountConflict = true
	save(t, db, change{key: "s", events: []meter.Event{
		used("a", "claude", "default", 100), used("b", "codex", "openai", 20), used("c", "antigravity", "x", 3),
		used("d", "antigravity-cli", "y", 4), used("e", "opencode", "opencode-go", 5), direct, disputed,
	}})
	for sub, want := range map[string]int64{"claude": 1, "chatgpt": 1, "google-ai-ultra": 2, "opencode-go": 1, "other": 0} {
		if got := read(t, db, Filter{Subscription: sub}).Totals; got.Count != 0 {
			t.Errorf("%s: a plain filter counted %d inferred requests", sub, got.Count)
		}
		got := read(t, db, Filter{Subscription: sub, Inferred: true}).Totals
		if got.Count != want || got.Unassigned != want {
			t.Errorf("%s: %d requests, %d unassigned, want %d", sub, got.Count, got.Unassigned, want)
		}
		if got := read(t, db, Filter{Subscription: sub, Inferred: true, Account: "someone"}).Totals; got.Count != 0 {
			t.Errorf("%s: an account needs evidence, got %d", sub, got.Count)
		}
	}
	// A confirmed subscription wins over the inferred one.
	p := meter.Preferences{Bindings: []meter.Binding{{Client: "claude", Connection: "default", From: instant.AddDate(0, 0, -1), Subscription: "api", Kind: "extra"}}}
	if err := db.commit(t.Context(), nil, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	if got := read(t, db, Filter{Subscription: "claude", Inferred: true}).Totals; got.Count != 0 {
		t.Fatal("counted a request that is confirmed elsewhere", got)
	}
	if got := read(t, db, Filter{Subscription: "api", Inferred: true}).Totals; got.Count != 1 || got.Unassigned != 0 {
		t.Fatal(got)
	}
}
