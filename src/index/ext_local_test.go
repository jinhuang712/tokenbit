package index

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// fileReader stands in for an adapter that finds quotas in files.
type fileReader struct {
	fakeReader
	offers []adapter.QuotaOffer
	quota  func(adapter.QuotaRequest) (adapter.QuotaResult, error)
	read   int
}

func (f *fileReader) Discover(ctx context.Context) (adapter.DiscoveryResult, error) {
	found, err := f.fakeReader.Discover(ctx)
	found.Offers = f.offers
	return found, err
}

func (f *fileReader) ReadLocalQuota(_ context.Context, req adapter.QuotaRequest) (adapter.QuotaResult, error) {
	f.read++
	return f.quota(req)
}

func offerOf(client, account string) adapter.QuotaOffer {
	return adapter.QuotaOffer{Subscription: "ext.acme.pro", Client: client, Profile: "p", Account: account}
}

func readsFiles(t *testing.T) (*Store, *fileReader) {
	t.Helper()
	db := database(t)
	reg := registerAble(t, db, "acme", adapter.CapQuotaLocal)
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	return db, &fileReader{
		reg: reg, looks: make(chan string, 16), offers: []adapter.QuotaOffer{offerOf("ext.acme.app", "one")},
		quota: func(req adapter.QuotaRequest) (adapter.QuotaResult, error) {
			o := spent(30)
			o.Origin, o.Client, o.Account = "adapter_quota", req.Client, req.Account
			return adapter.QuotaResult{Observations: []meter.Observation{o}}, nil
		},
	}
}

func localStates(t *testing.T, db *Store) []LocalQuotaState {
	t.Helper()
	states, err := db.AdapterStates(t.Context())
	if err != nil || len(states) != 1 {
		t.Fatal(states, err)
	}
	return states[0].LocalQuota
}

func TestFilesAreReadWithEveryTurn(t *testing.T) {
	db, reader := readsFiles(t)
	reader.offers = append(reader.offers, reader.offers[0], offerOf("opencode", "two"))
	turn := func() error { return db.syncAdapter(t.Context(), reader.reg, reader, nil).failure() }
	if err := turn(); err != nil {
		t.Fatal(err)
	}
	r, err := db.Query(t.Context(), Request{Command: "windows"})
	if err != nil || len(r.Observations) != 2 || r.Observations[0].Stale || *r.Observations[0].UsedPercent != 30 || len(r.Quota) != 0 || reader.read != 2 {
		t.Fatalf("read %d: %+v %v", reader.read, r.Observations, err)
	}
	// A tool that its owner turned off is left alone, whoever knows its login.
	turnOff(t, db, `"opencode"`)
	if err := turn(); err != nil || reader.read != 3 {
		t.Fatal(reader.read, err)
	}
	// So is an adapter that went off while it was reading.
	reader.quota = func(adapter.QuotaRequest) (adapter.QuotaResult, error) {
		_, err := adapter.DisableAdapter(db.dir, "acme")
		return adapter.QuotaResult{Observations: []meter.Observation{spent(99)}}, err
	}
	if err := turn(); err != nil {
		t.Fatal(err)
	}
	list, err := db.ExtObservations(t.Context())
	if err != nil || len(list) != 2 || *list[0].UsedAmount != 30 || *list[1].UsedAmount != 30 {
		t.Fatal("a late reading was taken", list, err)
	}
}

func TestAFileThatCannotBeReadIsTold(t *testing.T) {
	db, reader := readsFiles(t)
	good := reader.quota
	turn := func() extResult { return db.syncAdapter(t.Context(), reader.reg, reader, nil) }
	turn()
	before := localStates(t, db)
	if len(before) != 1 || before[0].LastRead.IsZero() || before[0].LastError != "" {
		t.Fatalf("%+v", before)
	}
	reader.quota = func(adapter.QuotaRequest) (adapter.QuotaResult, error) {
		return adapter.QuotaResult{}, adapter.ErrAdapterFailed
	}
	res := turn()
	if !errors.Is(res.failure(), adapter.ErrAdapterFailed) || res.err != nil || stateOf(t, db, "ext.acme.app").Status != extReady {
		t.Fatal("it holds up the usage, or nobody learns of it", res)
	}
	if now := localStates(t, db); now[0].LastError != "adapter_failed" || !now[0].LastRead.Equal(before[0].LastRead) {
		t.Fatalf("%+v", now)
	}
	reader.quota = func(adapter.QuotaRequest) (adapter.QuotaResult, error) {
		return adapter.QuotaResult{Code: "missing_key"}, nil
	}
	if err := turn().failure(); err != nil || localStates(t, db)[0].LastError != "missing_key" {
		t.Fatal(err, localStates(t, db))
	}
	// What Tokenbit says about an adapter is not for the adapter to say.
	reader.quota = func(adapter.QuotaRequest) (adapter.QuotaResult, error) {
		return adapter.QuotaResult{Code: "digest_mismatch"}, nil
	}
	if err := turn().failure(); err != nil || localStates(t, db)[0].LastError != codeFailed {
		t.Fatal(err, localStates(t, db))
	}
	reader.quota = good
	time.Sleep(2 * time.Millisecond) // times are kept in milliseconds
	turn()
	if now := localStates(t, db); now[0].LastError != "" || !now[0].LastRead.After(before[0].LastRead) {
		t.Fatalf("%+v", now)
	}
	reader.offers = nil
	turn()
	if now := localStates(t, db); len(now) != 0 {
		t.Fatal("a login that is gone is still told of", now)
	}
}

// manyFiles is an adapter with so many quotas in files, by the number of their
// account. It names the first one more often than one turn has room for.
func manyFiles(t *testing.T, count int) (db *Store, reader *fileReader, asked map[string]int) {
	t.Helper()
	db, reader = readsFiles(t)
	reader.looks = make(chan string, 2*maxLocalQuotas)
	first := reader.offers[0]
	first.Account = "00"
	reader.offers = slices.Repeat([]adapter.QuotaOffer{first}, 2*maxLocalQuotas)
	for i := range count {
		one := first
		one.Account = fmt.Sprintf("%02d", i)
		reader.offers = append(reader.offers, one)
	}
	asked = map[string]int{}
	good := reader.quota
	reader.quota = func(req adapter.QuotaRequest) (adapter.QuotaResult, error) {
		asked[req.Account]++
		if req.Account == "07" { // which has its turn all the same
			return adapter.QuotaResult{}, adapter.ErrAdapterFailed
		}
		return good(req)
	}
	return db, reader, asked
}

// One turn has room for so many. Whatever does not fit into it comes first in the
// next one, and what is named twice takes no room.
func TestEveryQuotaInFilesHasItsTurn(t *testing.T) {
	db, reader, asked := manyFiles(t, maxLocalQuotas+1)
	turn := func() {
		t.Helper()
		before := reader.read
		if err := db.syncAdapter(t.Context(), reader.reg, reader, nil).err; err != nil {
			t.Fatal(err)
		}
		if got := reader.read - before; got != maxLocalQuotas {
			t.Fatalf("%d quotas in one turn, want %d", got, maxLocalQuotas)
		}
	}
	turn()
	if len(asked) != maxLocalQuotas || asked["32"] != 0 {
		t.Fatal(asked)
	}
	turn()
	if asked["32"] != 1 {
		t.Fatal("the last one never has its turn", asked)
	}
	for range maxLocalQuotas - 1 { // each has been left out once by then
		turn()
	}
	for account, n := range asked {
		if n != maxLocalQuotas {
			t.Errorf("%s was read %d times in %d turns", account, n, maxLocalQuotas+1)
		}
	}
	if states := localStates(t, db); len(states) != maxLocalQuotas+1 {
		t.Fatal(len(states), "are known")
	}
	reader.offers = reader.offers[:len(reader.offers)-1] // which all fit now
	clear(asked)
	turn()
	if len(asked) != maxLocalQuotas {
		t.Fatal(asked)
	}
}
