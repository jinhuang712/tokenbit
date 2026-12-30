package index

import (
	"fmt"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func TestWriterRepriceAndPreparedBatchCommit(t *testing.T) {
	db := database(t)
	at := instant
	ev1 := meter.Event{
		ID: "opencode:m1", Session: "s1", Client: "opencode", Provider: "openai", Connection: "direct",
		Profile: "default", Model: "gpt-6.2-sol", At: at, Basis: "opencode_message",
		MirrorIDs: []string{"link-a", "link-b"},
		Input:     100, Cached: 20, Output: 50, Total: 150,
	}
	ev2 := ev1
	ev2.ID = "opencode:m2"
	ev2.At = at.Add(time.Second)
	ev2.MirrorIDs = nil

	if err := db.commit(t.Context(), []change{{key: "f1", replace: true, events: []meter.Event{ev1, ev2}}}, Status{}, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	before := read(t, db, Filter{})
	if before.Totals.Count != 2 || before.Totals.Unassigned != 2 || before.Totals.Attributed != 0 {
		t.Fatalf("unexpected initial totals: %+v", before.Totals)
	}

	// Rebind with custom pricing and verify single-pass reprice updates derived columns.
	prefs := meter.Preferences{
		Bindings: []meter.Binding{{
			Client: "opencode", Connection: "direct", Profile: "default", Target: "personal",
			From: at.Add(-time.Minute), Subscription: "opencode-go", Kind: "included",
		}},
		Prices: []meter.Price{{
			Model: "gpt-6.2-sol", From: at.Add(-time.Minute), Until: at.Add(time.Hour),
			Input: 1000, Output: 2000, Read: 100,
		}},
	}
	if err := db.commit(t.Context(), nil, Status{}, prefs, true); err != nil {
		t.Fatal(err)
	}
	after := read(t, db, Filter{Account: "personal", Subscription: "opencode-go"})
	if after.Totals.Count != 2 || after.Totals.Attributed != 300 || after.Totals.Priced != 2 || after.Totals.Nano != 2*(80*1000+20*100+50*2000) {
		t.Fatalf("unexpected repriced totals: %+v", after.Totals)
	}
}

func TestANewCatalogWritesOnlyWhatItChanges(t *testing.T) {
	db := database(t)
	same, dearer := event("same", 100, 10), event("dearer", 100, 10)
	save(t, db, change{key: "f", events: []meter.Event{same, dearer}})
	place := func(id string) (row int, price string) {
		t.Helper()
		if err := db.db.QueryRowContext(t.Context(), "SELECT rowid,price FROM ledger WHERE id=?", id).Scan(&row, &price); err != nil {
			t.Fatal(err)
		}
		return row, price
	}
	// As an earlier catalog left them, in which one of the two cost another amount.
	const old = meter.CatalogPrefix + "2026-01-01"
	if _, err := db.db.ExecContext(t.Context(), `UPDATE facts SET price=?1; UPDATE ledger SET price=?1;
 UPDATE facts SET nano=nano-1 WHERE id='dearer'; UPDATE ledger SET nano=nano-1 WHERE id='dearer';
 DELETE FROM changed; UPDATE metadata SET value=?1 WHERE key='catalog'`, old); err != nil {
		t.Fatal(err)
	}
	stays, _ := place("same")
	moves, _ := place("dearer")
	if err := db.commit(t.Context(), nil, Status{}, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	if row, price := place("same"); row != stays || price != old {
		t.Error("the same estimate was written again", row, price)
	}
	if row, price := place("dearer"); row == moves || price != meter.PriceCatalog {
		t.Error("the new estimate was not written", row, price)
	}
	if r := read(t, db, Filter{Group: "price"}); len(r.Groups) != 1 || r.Groups[0].Key != meter.PriceCatalog {
		t.Error("one catalog has one label", r.Groups)
	}
	for _, e := range read(t, db, Filter{Session: "s"}).Events {
		if e.Price != meter.PriceCatalog {
			t.Error("a request names the catalog of now", e.Price)
		}
	}
}

func TestTheLedgerIsReckonedInParts(t *testing.T) {
	db := database(t)
	const requests = 2*ledgerPartSize + 7
	var first, second []meter.Event
	for i := range requests {
		e := event(fmt.Sprintf("r%05d", i), 100, 10)
		if first = append(first, e); i%3 == 0 {
			e.Input, e.Total = 50, 50 // a copy with a poorer measurement
			e.NoCache, e.Cached = true, 0
			second = append(second, e)
		}
	}
	save(t, db, change{key: "a", events: first}, change{key: "b", events: second})
	if all := read(t, db, Filter{}).Totals; all.Count != requests || all.Total != 100*requests {
		t.Fatalf("%d requests with %d tokens", all.Count, all.Total)
	}
	var left int
	if err := db.db.QueryRowContext(t.Context(), "SELECT count(*) FROM changed").Scan(&left); err != nil || left != 0 {
		t.Fatal("some requests still wait", left, err)
	}
}
