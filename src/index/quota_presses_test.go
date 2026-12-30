package index

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// logins gives one switch with so many accounts of acme: what turns each of them
// on, and what turns each off.
func logins(reg adapter.RegisteredAdapter, count int) (on, off []QuotaAction) {
	for i := range count {
		src := acmeSource()
		src.Account = fmt.Sprintf("login-%02d", i)
		on = append(on, QuotaAction{Source: src, Enable: true, Grant: grantOf(reg)})
		off = append(off, QuotaAction{Source: src})
	}
	return on, off
}

// checksOf tells how many checks of a subscription are on in the index.
func checksOf(t *testing.T, db *Store, subscription string) (known, on int) {
	t.Helper()
	all, err := db.bindings(context.WithoutCancel(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range all {
		if b.Subscription != subscription {
			continue
		}
		known++
		if b.Enabled {
			on++
		}
	}
	return known, on
}

func revisionOf(t *testing.T, db *Store) (revision int64) {
	t.Helper()
	if err := db.db.QueryRowContext(t.Context(), "SELECT revision FROM observation").Scan(&revision); err != nil {
		t.Fatal(err)
	}
	return revision
}

// neverAnswers is a service that takes its time, and tells who was asked.
func neverAnswers(asked *atomic.Int32) extQuotaFetch {
	return func(ctx context.Context, _ quota.Source, _ string) quota.Result {
		asked.Add(1)
		<-ctx.Done()
		return quota.Result{Code: "timeout"}
	}
}

// The page had drawn one account of three as on when its owner pressed the
// switch. All of them go off, in one piece, and stay off after the next start.
func TestASwitchGoesOffForAllThatIsAsked(t *testing.T) {
	db := database(t)
	reg := registerAble(t, db, "acme", adapter.CapQuotaActive)
	on, off := logins(reg, quotaMaxConcurrent+2) // so that some still wait for their turn
	other := on[0]
	other.Source.Subscription = "ext.acme.other"
	var asked atomic.Int32
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{adapter: neverAnswers(&asked)})
	db.SwitchQuota(other)
	eventually(t, "the other switch", func() bool { _, n := checksOf(t, db, "ext.acme.other"); return n == 1 })
	before := revisionOf(t, db)
	db.SwitchQuota(on...)
	eventually(t, "some are asked", func() bool { return asked.Load() == quotaMaxConcurrent })
	if _, n := checksOf(t, db, "ext.acme.pro"); n != len(on) || revisionOf(t, db) != before+1 {
		t.Fatal(n, "are on, after", revisionOf(t, db)-before, "changes")
	}
	db.SwitchQuota(off[0])
	eventually(t, "it goes off", func() bool { _, n := checksOf(t, db, "ext.acme.pro"); return n != len(on) })
	if known, n := checksOf(t, db, "ext.acme.pro"); n != 0 || known != len(on) || revisionOf(t, db) != before+2 {
		t.Fatal(n, "are still on, after", revisionOf(t, db)-before, "changes")
	}
	if _, n := checksOf(t, db, "ext.acme.other"); n != 1 {
		t.Fatal("the switch of another subscription went off")
	}
	cancel()
	asked.Store(0)
	again, stop := context.WithTimeout(t.Context(), 20*time.Second)
	startQuotaObserver(t, again, stop, db, quotaOptions{adapter: neverAnswers(&asked)})
	eventually(t, "the next start", func() bool { return asked.Load() == 1 })
	db.SwitchQuota(QuotaAction{Source: other.Source})
	eventually(t, "the last one goes off", func() bool { _, n := checksOf(t, db, "ext.acme.other"); return n == 0 })
	if asked.Load() != 1 {
		t.Fatal("what was off is asked after a start")
	}
}

// Nobody has to be there to take a press, and there can be any number of them.
func TestEveryPressIsTakenInOrder(t *testing.T) {
	db := database(t)
	on, off := logins(registerAble(t, db, "acme", adapter.CapQuotaActive), 3)
	const presses = 200
	for range presses {
		db.SwitchQuota(on...)
		db.SwitchQuota(off...)
	}
	db.SwitchQuota()
	db.SwitchQuota(on[:2]...)
	before := revisionOf(t, db)
	var asked atomic.Int32
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{adapter: neverAnswers(&asked)})
	eventually(t, "the last press", func() bool { return asked.Load() == 2 })
	if known, n := checksOf(t, db, "ext.acme.pro"); known != 3 || n != 2 || revisionOf(t, db) != before+2*presses+1 {
		t.Fatal(known, n, revisionOf(t, db)-before)
	}
}

// The owner turns a check off and quits the app at once.
func TestAPressOutlastsTheApp(t *testing.T) {
	db := database(t)
	on, off := logins(registerAble(t, db, "acme", adapter.CapQuotaActive), 3)
	var asked atomic.Int32
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	notify := func() { // which comes in the middle of the loop, once everything is on
		if ctx.Err() == nil {
			db.SwitchQuota(off[1])
			cancel()
		}
	}
	db.SwitchQuota(on...)
	if err := db.observeQuota(ctx, quotaOptions{adapter: neverAnswers(&asked), notify: notify}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if known, n := checksOf(t, db, "ext.acme.pro"); known != 3 || n != 0 || asked.Load() != 0 {
		t.Fatalf("%d of %d are on after the end, and %d were asked", n, known, asked.Load())
	}
	work, done := outlasting(ctx, 10*time.Millisecond)
	defer done()
	if work.Err() != nil {
		t.Fatal("no time is left")
	}
	<-work.Done()
}

// What stopped a check is said until its owner presses the switch again, whichever
// login that is for.
func TestAPressAnswersToWhatStoppedACheck(t *testing.T) {
	db := database(t)
	on, _ := logins(registerAble(t, db, "acme", adapter.CapQuotaActive), 2)
	stopped := quotaBinding{Source: on[0].Source, Code: codeChanged, Another: true}
	if err := db.saveQuota(t.Context(), stopped, nil); err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{adapter: neverAnswers(&asked)})
	db.SwitchQuota(on[1])
	eventually(t, "the other login", func() bool { return asked.Load() == 1 })
	all, err := db.bindings(t.Context())
	if err != nil || len(all) != 2 || all[0].Enabled == all[1].Enabled {
		t.Fatal(all, err)
	}
	for _, b := range all {
		if b.Source == stopped.Source && (b.Enabled || b.Code != codeDisabled || !b.Another) {
			t.Fatalf("%+v", b)
		}
	}
}

// The loop may come across a refresh before the press that the owner made first.
// It takes the press first, so that nobody is asked for what was just turned off.
func TestARefreshTakesThePressesBeforeIt(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "claude")
	slot := &quotaSlot{Source: src, Enabled: true}
	r := &quotaRunner{store: db, slots: quotaSlots{src.ID(): slot}, notify: func() {}}
	db.SwitchQuota(QuotaAction{Source: src})
	done := make(chan struct{})
	if err := r.handleAction(t.Context(), QuotaAction{Refresh: true, Done: done}); err != nil {
		t.Fatal(err)
	}
	if slot.Enabled || slot.manual || slot.Code != codeDisabled {
		t.Fatalf("%+v", slot)
	}
	r.refresh.settle()
	select {
	case <-done:
	default:
		t.Fatal("the refresh waits for a check that is off")
	}
}

// The retry beside one account must not renew its neighbour's credentials.
func TestRecoveryTouchesOnlyTheFailedCheck(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "claude")
	bad := &quotaSlot{Source: src, Enabled: true, Code: "unauthorized"}
	good := &quotaSlot{Source: src, Enabled: true, Code: "ok", Pin: "keep", LocalAsOf: time.Now()}
	good.Profile, good.Account = "second", "claude-second"
	before := good.quotaBinding
	r := &quotaRunner{store: db, slots: quotaSlots{src.ID(): bad, good.ID(): good}, notify: func() {}}
	retry := QuotaAction{Source: src, Enable: true, ReplaceID: src.ID()}
	db.SwitchQuota(retry)
	if err := r.takePresses(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !bad.Enabled || bad.Code != "pending" || good.quotaBinding != before {
		t.Errorf("unexpected retry %v %v", bad, good)
	}
	bad.Code = "ok"
	if err := r.takePress(t.Context(), []QuotaAction{retry}); err != nil || bad.Code != "ok" {
		t.Fatal("late retry overrode a good check", err)
	}
	bad.Code = "account_mismatch"
	retry.Source.Account = good.Account
	if err := r.takePress(t.Context(), []QuotaAction{retry}); err != nil || !bad.Enabled || bad.Code != "account_mismatch" {
		t.Fatal("conflicting replacement", err)
	}
	retry.Source.Account = "claude-replacement"
	if err := r.takePress(t.Context(), []QuotaAction{retry}); err != nil {
		t.Fatal(err)
	}
	changed := r.slots[retry.Source.ID()]
	if bad.Enabled || changed == nil || !changed.Enabled || good.quotaBinding != before {
		t.Fatal("did not replace only the failed account")
	}
}

func TestStaleApprovalPreservesTheFailedCheck(t *testing.T) {
	db := database(t)
	on, _ := logins(registerAble(t, db, "acme", adapter.CapQuotaActive), 2)
	old := &quotaSlot{Source: on[0].Source, Enabled: true, Code: "unauthorized", Grant: on[0].Grant, Pin: "keep", Inventory: &quota.Inventory{}}
	if err := db.saveQuota(t.Context(), old.quotaBinding, nil); err != nil {
		t.Fatal(err)
	}
	before, rev := old.quotaBinding, revisionOf(t, db)
	r := quotaRunner{store: db, slots: quotaSlots{old.ID(): old}, notify: func() { t.Error("stale grant wrote a revision") }}
	if !db.consents().canReplace(on[0], old) {
		t.Fatal("known grant rejected")
	}
	for _, retry := range on {
		retry.ReplaceID = old.ID()
		retry.Grant = "no-longer-current"
		if err := r.takePress(t.Context(), []QuotaAction{retry}); err != nil {
			t.Fatal(err)
		}
		if old.quotaBinding != before || len(r.slots) != 1 || revisionOf(t, db) != rev {
			t.Fatal("stale consent changed a binding", old)
		}
	}
}
