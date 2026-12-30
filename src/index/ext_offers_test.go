package index

import (
	"errors"
	"testing"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

func TestOffersSayWhyTheyCannotBeTakenUp(t *testing.T) {
	db := database(t)
	reg := registerAble(t, db, "acme", adapter.CapQuotaActive)
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	mine := offerOf("ext.acme.app", "one")
	foreign := mine
	foreign.Subscription = "chatgpt" // which no sanitizer lets through
	if err := errors.Join(db.SaveCatalog(t.Context(), "acme", reg.Manifest.Catalog()), db.saveDiscovery(t.Context(), reg, adapter.DiscoveryResult{Offers: []adapter.QuotaOffer{mine, mine, foreign}})); err != nil {
		t.Fatal(err)
	}
	want := func(what, reason string) {
		t.Helper()
		r, err := db.Query(t.Context(), Request{Command: "discover"})
		if err != nil || len(r.QuotaOffers) != 1 {
			t.Fatalf("%s: %+v %v", what, r.QuotaOffers, err)
		}
		if o := r.QuotaOffers[0]; o.BlockedReason != reason || o.Available != (reason == "") || o.Enabled || o.LocalOnly || o.Source() != (QuotaOfferView{Adapter: "acme", Client: mine.Client, Profile: "p", Account: "one", Subscription: mine.Subscription}).Source() {
			t.Fatalf("%s: %+v", what, o)
		}
	}
	want("as it is", "")
	if err := db.saveDiscoveryError(t.Context(), "acme", "digest_mismatch"); err != nil {
		t.Fatal(err)
	}
	want("its bytes changed", "digest_mismatch")
	if err := db.saveDiscovery(t.Context(), reg, adapter.DiscoveryResult{Offers: []adapter.QuotaOffer{mine}}); err != nil {
		t.Fatal(err)
	}
	if err := db.commit(t.Context(), nil, Status{}, meter.Preferences{Disabled: []string{"ext.acme.app"}}, false); err != nil {
		t.Fatal(err)
	}
	want("its client is off", codeInactive)
	if _, err := adapter.DisableAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	want("it is off", "adapter_disabled")
	if _, err := adapter.RemoveAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	if r, err := db.Query(t.Context(), Request{Command: "discover"}); err != nil || len(r.QuotaOffers) != 0 {
		t.Fatal("an adapter that is gone still offers something", r.QuotaOffers, err)
	}
	if r, err := db.Query(t.Context(), Request{Command: "windows"}); err != nil || r.QuotaOffers != nil {
		t.Fatal("offers belong to what was discovered", r.QuotaOffers, err)
	}
}

func TestStaleDiscoveryOffersAreWithheldAfterReplacement(t *testing.T) {
	db := database(t)
	first := registerAble(t, db, "acme", adapter.CapQuotaLocal)
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	mine := offerOf("ext.acme.app", "one")
	if err := errors.Join(db.SaveCatalog(t.Context(), "acme", first.Manifest.Catalog()), db.saveDiscovery(t.Context(), first, adapter.DiscoveryResult{Offers: []adapter.QuotaOffer{mine}})); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.RemoveAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	replacement := registerAble(t, db, "acme", adapter.CapQuotaActive)
	if grantOf(replacement) == grantOf(first) {
		t.Fatal("replacement shared the old grant")
	}
	r, err := db.Query(t.Context(), Request{Command: "discover"})
	if err != nil || len(r.QuotaOffers) != 0 {
		t.Fatalf("stale offers leaked to replacement: %+v %v", r.QuotaOffers, err)
	}
	if err := db.saveDiscovery(t.Context(), replacement, adapter.DiscoveryResult{Offers: []adapter.QuotaOffer{mine}}); err != nil {
		t.Fatal(err)
	}
	if r, err = db.Query(t.Context(), Request{Command: "discover"}); err != nil || len(r.QuotaOffers) != 1 || r.QuotaOffers[0].Grant != grantOf(replacement) || r.QuotaOffers[0].LocalOnly {
		t.Fatalf("rediscovered offer missing or wrong: %+v %v", r.QuotaOffers, err)
	}
}
