package index

import (
	"errors"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// A sign lasts as long as any other, and no adapter can put one into the future.
func TestSignsOfAnAdapterGrowOld(t *testing.T) {
	db := database(t)
	reg := register(t, db, "acme")
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	hint := adapter.SubscriptionHint{Subscription: "ext.acme.pro", Client: "ext.acme.app", Last: time.Now().AddDate(1, 0, 0).UTC()}
	if err := errors.Join(db.SaveCatalog(t.Context(), "acme", reg.Manifest.Catalog()), db.saveDiscovery(t.Context(), reg, adapter.DiscoveryResult{Hints: []adapter.SubscriptionHint{hint}})); err != nil {
		t.Fatal(err)
	}
	for days, want := range map[int]bool{0: true, 34: true, 36: false} {
		r, err := db.Query(t.Context(), Request{Command: "discover", Now: time.Now().AddDate(0, 0, days).Add(time.Second)})
		if err != nil || (len(r.Found) == 1) != want || want && r.Found[0].Signs[0] != "adapter_discovery" {
			t.Fatal(days, r.Found, err)
		}
	}
}

// The index only learns of a removal when the app writes to it next. Nobody has
// to wait for that.
func TestARemovedAdapterGivesNoSignAnymore(t *testing.T) {
	db, reg := prepared(t)
	hints := adapter.DiscoveryResult{Hints: []adapter.SubscriptionHint{{Subscription: "ext.acme.pro", Client: "ext.acme.app"}}}
	if err := errors.Join(db.SaveCatalog(t.Context(), "acme", reg.Manifest.Catalog()), db.saveDiscovery(t.Context(), reg, hints)); err != nil {
		t.Fatal(err)
	}
	found := func() int {
		t.Helper()
		r, err := db.Query(t.Context(), Request{Command: "discover"})
		if err != nil {
			t.Fatal(err)
		}
		return len(r.Found)
	}
	if found() != 1 {
		t.Fatal("no sign of it")
	}
	if _, err := adapter.RemoveAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	if found() != 0 {
		t.Fatal("it is still said to see something")
	}
	// It never had a source, and nothing of it stays behind either.
	if err := db.SyncAdaptersOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if states, err := db.AdapterStates(t.Context()); err != nil || len(states) != 0 {
		t.Fatal(states, err)
	}
}
