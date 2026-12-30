package index

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

func waiting(t *testing.T, db *Store) int {
	t.Helper()
	files, err := adapter.InboxFiles(db.dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}

func TestNothingIsTakenForAClientThatIsOff(t *testing.T) {
	db, reg := prepared(t)
	turnOff(t, db, `"ext.acme.app"`)
	handOver(t, db, reg, handed("1", "app"), handed("2", "cli"))
	if got := read(t, db, Filter{}).Totals; got.Total != 105 || waiting(t, db) != 0 {
		t.Fatal(got, waiting(t, db))
	}
	if off, on := stateOf(t, db, "ext.acme.app"), stateOf(t, db, "ext.acme.cli"); off.Status != extDisabled || off.Dropped != 1 || on.Status != extReady || on.Dropped != 0 {
		t.Fatalf("%+v %+v", off, on)
	}
	turnOff(t, db, "")
	handOver(t, db, reg, handed("1", "app"))
	if got := read(t, db, Filter{}).Totals; got.Total != 110 {
		t.Fatal(got)
	}
	if on := stateOf(t, db, "ext.acme.app"); on.Status != extReady || on.Dropped != 1 {
		t.Fatalf("%+v", on)
	}
}

func TestUsageWaitsForItsAdapter(t *testing.T) {
	db, reg := prepared(t)
	if _, err := adapter.DisableAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	handOver(t, db, reg, handed("1", "app"))
	if got := read(t, db, Filter{}).Totals; got.Total != 100 || waiting(t, db) != 1 {
		t.Fatal("it is taken, or lost", got, waiting(t, db))
	}
	// A scan of another adapter does not wait with it.
	if err := adapter.QueueScan(db.dir, "other"); err != nil {
		t.Fatal(err)
	}
	all, err := adapter.LoadRegistry(db.dir)
	if err != nil {
		t.Fatal(err)
	}
	if scans, err := db.takeInbox(t.Context(), all); err != nil || !slices.Equal(scans, []string{"other"}) || waiting(t, db) != 1 {
		t.Fatal(scans, err, waiting(t, db))
	}
	if _, err := adapter.EnableAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	takeAll(t, db)
	if got := read(t, db, Filter{}).Totals; got.Total != 105 || waiting(t, db) != 0 {
		t.Fatal("it is not taken when the adapter is on", got, waiting(t, db))
	}
	// Too much of it goes, the oldest first, and the source says so.
	if _, err := adapter.DisableAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	for i := range maxExtWaiting + 3 {
		usage, err := adapter.DecodeIngest(reg, []byte(handed(fmt.Sprint("more", i), "app")+"\n"+`{"type":"done","mode":"incremental","complete":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if err = adapter.QueueUsage(db.dir, "acme", usage); err != nil {
			t.Fatal(err)
		}
	}
	takeAll(t, db)
	if waiting(t, db) != maxExtWaiting || stateOf(t, db, "ext.acme.app").Dropped != 3 {
		t.Fatal(waiting(t, db), stateOf(t, db, "ext.acme.app"))
	}
	if _, err := adapter.RemoveAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	takeAll(t, db)
	if got := read(t, db, Filter{}).Totals; got.Total != 105 || waiting(t, db) != 0 {
		t.Fatal("something waits for an adapter that is gone", got, waiting(t, db))
	}
}
