package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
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
