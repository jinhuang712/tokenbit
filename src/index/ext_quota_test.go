package index

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func acmeSource() quota.Source {
	return quota.Source{Adapter: "acme", Client: "ext.acme.app", Profile: "p", Account: "acme-current", Subscription: "ext.acme.pro"}
}

// spent is a reading of a budget from the check of acme.
func spent(used float64) meter.Observation {
	limit := 100.0
	return meter.Observation{
		Kind: meter.ObservationBudget, Origin: "adapter:acme", Adapter: "acme", Client: "ext.acme.app", Profile: "p", Account: "acme-current", Subscription: "ext.acme.pro",
		Pool: "main", AsOf: time.Now().UTC(), Currency: "USD", UsedAmount: &used, LimitAmount: &limit,
	}
}

// slowCheck is a check of acme that is under way until somebody answers it.
type slowCheck struct {
	db      *Store
	on      QuotaAction // turns it on
	actions chan QuotaAction
	stop    func() // and wait for its end
	asked   chan quota.Source
	answer  chan quota.Result
}

func startSlowCheck(t *testing.T) *slowCheck {
	t.Helper()
	db := database(t)
	reg := registerAble(t, db, "acme", adapter.CapQuotaActive)
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	c := &slowCheck{db: db, stop: func() {}, on: QuotaAction{Source: acmeSource(), Enable: true, Grant: grantOf(reg)}, actions: make(chan QuotaAction, 4), asked: make(chan quota.Source, 4), answer: make(chan quota.Result, 4)}
	c.start(t)
	c.actions <- c.on
	if src := <-c.asked; src != acmeSource() {
		t.Fatal(src)
	}
	return c
}

func (c *slowCheck) start(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	ended := make(chan error, 1)
	go func() {
		ended <- c.db.observeQuota(ctx, quotaOptions{actions: c.actions, adapter: func(_ context.Context, src quota.Source, _ string) quota.Result {
			c.asked <- src
			return <-c.answer // whatever becomes of it meanwhile
		}})
	}()
	c.stop = sync.OnceFunc(func() {
		cancel()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Error("the loop ended by itself:", err)
		}
	})
	t.Cleanup(c.stop)
}

func (c *slowCheck) binding(t *testing.T) quotaBinding {
	t.Helper()
	all, err := c.db.bindings(t.Context())
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	return all[0]
}

func (c *slowCheck) kept(t *testing.T) int {
	t.Helper()
	list, err := c.db.ExtObservations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

// Nobody tells the loop that the adapter went off, so that only the answer
// itself can come too late.
func TestALateAnswerIsNotTaken(t *testing.T) {
	c := startSlowCheck(t)
	if _, err := adapter.DisableAdapter(c.db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.EnableAdapter(c.db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	c.answer <- quota.Result{Observations: []meter.Observation{spent(10)}}
	eventually(t, "the consent ends", func() bool { return !c.binding(t).Enabled })
	if b := c.binding(t); c.kept(t) != 0 || b.Code != quota.AdapterDisabled || !b.LastSuccess.IsZero() {
		t.Fatalf("%d readings, %+v", c.kept(t), b)
	}
}

// Another login shows in the answer, or already in what the adapter offers. Both
// end the consent, and no time brings it back.
func TestAnotherLoginEndsTheConsent(t *testing.T) {
	c := startSlowCheck(t)
	c.answer <- quota.Result{Subject: "a", Observations: []meter.Observation{spent(10)}}
	eventually(t, "the first answer", func() bool { return c.binding(t).Code == "ok" })
	for _, res := range []quota.Result{{Subject: "b", Observations: []meter.Observation{spent(20)}}, {Code: codeChanged}} {
		c.actions <- QuotaAction{Source: acmeSource()}
		c.actions <- c.on
		<-c.asked
		c.answer <- quota.Result{Subject: "a", Observations: []meter.Observation{spent(11)}}
		eventually(t, "it goes on", func() bool { return c.binding(t).Code == "ok" })
		ask := c.askNow(t)
		c.answer <- res
		<-ask
		if b := c.binding(t); b.Enabled || b.Code != codeChanged || b.Grant != "" || b.Pin != "" || !b.Another || !b.Next.IsZero() || !b.RetryAt.IsZero() || b.LastAttempt.IsZero() {
			t.Fatalf("%+v", b)
		}
		if list, err := c.db.ExtObservations(t.Context()); err != nil || len(list) != 1 || *list[0].UsedAmount != 11 {
			t.Fatal("the readings of another login were taken", list, err)
		}
		<-c.refresh()
		if len(c.asked) != 0 {
			t.Fatal("somebody is asked again")
		}
	}
}

func (c *slowCheck) refresh() <-chan struct{} {
	done := make(chan struct{})
	c.actions <- QuotaAction{Refresh: true, Done: done}
	return done
}

// askNow has the check run although it was just answered, and waits until it does.
func (c *slowCheck) askNow(t *testing.T) (answered <-chan struct{}) {
	t.Helper()
	c.stop()
	b := c.binding(t)
	b.Next, b.LastAttempt = time.Time{}, time.Time{}
	if err := c.db.saveQuota(t.Context(), b, nil); err != nil {
		t.Fatal(err)
	}
	c.start(t)
	<-c.asked
	return c.refresh()
}

func TestAnAnswerAfterTheSwitchIsNotTaken(t *testing.T) {
	c := startSlowCheck(t)
	c.actions <- QuotaAction{Source: acmeSource()}
	eventually(t, "it is off", func() bool { return c.binding(t).Code == "disabled" })
	c.answer <- quota.Result{Observations: []meter.Observation{spent(10)}}
	c.actions <- c.on
	<-c.asked
	c.answer <- quota.Result{Observations: []meter.Observation{spent(95)}}
	eventually(t, "the second answer", func() bool { return c.binding(t).Code == "ok" })
	list, err := c.db.ExtObservations(t.Context())
	if err != nil || len(list) != 1 || *list[0].UsedAmount != 95 {
		t.Fatal(list, err)
	}
	if b := c.binding(t); b.Next.Sub(b.LastAttempt) != time.Minute {
		t.Fatal("a budget that is nearly used up is read every minute, not after", b.Next.Sub(b.LastAttempt))
	}
}

// A run takes a while, and its adapter can become another one meanwhile.
func TestAnAnswerOfAnotherAdapterIsNotTaken(t *testing.T) {
	for name, tc := range map[string]struct {
		meanwhile func(t *testing.T, db *Store)
		res       quota.Result
		code      string
	}{
		"its bytes changed": {
			meanwhile: func(t *testing.T, db *Store) {
				t.Helper()
				entry := db.registered().entries["acme"].Entrypoint[0]
				program(t, entry, append(fileOf(t, entry), 'x'))
			},
			res: quota.Result{Observations: []meter.Observation{spent(10)}}, code: quota.AdapterChanged,
		},
		// Whoever runs it finds no files, and takes that for other ones.
		"it was removed": {
			meanwhile: func(t *testing.T, db *Store) {
				t.Helper()
				if _, err := adapter.RemoveAdapter(db.dir, "acme"); err != nil {
					t.Fatal(err)
				}
			},
			res: quota.Result{Code: quota.AdapterChanged}, code: quota.AdapterRemoved,
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := startSlowCheck(t)
			tc.meanwhile(t, c.db)
			c.answer <- tc.res
			eventually(t, "the consent ends", func() bool { return !c.binding(t).Enabled })
			if b := c.binding(t); c.kept(t) != 0 || b.Code != tc.code || b.Grant != "" || !b.LastSuccess.IsZero() {
				t.Fatalf("%d readings, %+v", c.kept(t), b)
			}
		})
	}
}

// lookingAsker is an adapter during whose look something happens.
type lookingAsker struct {
	fileReader
	online int
}

func (a *lookingAsker) ReadQuota(_ context.Context, req adapter.QuotaRequest) (adapter.QuotaResult, error) {
	a.online++
	return a.quota(req)
}

// The adapter looks for the login first. An owner who changes their mind in that
// moment has nobody asked online.
func TestNobodyIsAskedOnceTheConsentHasEnded(t *testing.T) {
	src := acmeSource()
	for name, tc := range map[string]struct {
		during func(t *testing.T, db *Store) error
		code   string
		online int
	}{
		"nothing happens": {during: func(*testing.T, *Store) error { return nil }, online: 1},
		"it goes off": {during: func(_ *testing.T, db *Store) error {
			_, err := adapter.DisableAdapter(db.dir, "acme")
			return err
		}, code: quota.AdapterDisabled},
		"it goes off and on": {during: func(_ *testing.T, db *Store) error {
			_, off := adapter.DisableAdapter(db.dir, "acme")
			_, on := adapter.EnableAdapter(db.dir, "acme")
			return errors.Join(off, on)
		}, code: quota.AdapterDisabled},
		"it is removed": {during: func(_ *testing.T, db *Store) error {
			_, err := adapter.RemoveAdapter(db.dir, "acme")
			return err
		}, code: quota.AdapterRemoved},
		"its client goes off": {during: func(t *testing.T, db *Store) error {
			t.Helper()
			turnOff(t, db, `"ext.acme.app"`)
			return nil
		}, code: codeInactive},
	} {
		t.Run(name, func(t *testing.T) {
			db, reader := readsFiles(t)
			reg := registerAble(t, db, "acme", adapter.CapQuotaActive)
			a := &lookingAsker{fileReader: *reader}
			a.offers = []adapter.QuotaOffer{offerOf(src.Client, src.Account)}
			a.during = func(context.Context) {
				if err := tc.during(t, db); err != nil {
					t.Error(err)
				}
			}
			if res := db.askOffer(t.Context(), a, src, grantOf(reg)); res.Code != tc.code || a.online != tc.online || (len(res.Observations) != 0) != (tc.online != 0) {
				t.Fatalf("asked %d times: %+v", a.online, res)
			}
		})
	}
}

func TestOnlyWhatIsOfferedIsAsked(t *testing.T) {
	src := acmeSource()
	mine := adapter.QuotaOffer{Subscription: src.Subscription, Client: src.Client, Profile: src.Profile, Account: src.Account}
	other, elsewhere := mine, mine
	other.Account, elsewhere.Profile = "somebody", "q"
	for want, offers := range map[string][]adapter.QuotaOffer{"": {elsewhere, mine}, codeChanged: {elsewhere, other}, codeInactive: {elsewhere}} {
		if _, code := offered(offers, src); code != want {
			t.Errorf("%q, want %q", code, want)
		}
	}
	if _, code := offered(nil, src); code != codeInactive {
		t.Error(code)
	}
}

// An adapter cannot say that a consent has ended, or that a login of Tokenbit's
// own is missing.
func TestAnAdapterSpeaksOnlyForItself(t *testing.T) {
	for code, want := range map[string]string{
		"": "", "rate_limited": "rate_limited", "unauthorized": "unauthorized", "missing_key": "missing_key",
		"digest_mismatch": codeFailed, "adapter_removed": codeFailed, "adapter_timeout": codeFailed, "ok": codeFailed, "pending": codeFailed, "disabled": codeFailed,
		"go_login_missing": codeFailed, "relay_stale": codeFailed, "claude_cache_stale": codeFailed, "invalid_adapter_registry": codeFailed,
	} {
		if got := adapterCode(code); got != want {
			t.Errorf("%s becomes %s, want %s", code, got, want)
		}
	}
	res := adapterResult(acmeSource(), adapter.QuotaResult{Code: "rate_limited", Observations: []meter.Observation{spent(1), aWindow(instant, 5)}})
	if res.Code != codePartial || len(res.Observations) != 2 || len(res.Samples) != 1 || res.Samples[0].Origin != "adapter:acme" {
		t.Fatalf("%+v", res)
	}
}

func TestTheLoginOfACheck(t *testing.T) {
	reading := quota.Result{Subject: "b", Observations: []meter.Observation{spent(1)}}
	unnamed := quota.Result{Observations: reading.Observations}
	for _, tc := range []struct {
		name, pin, after, code string
		renew, another         bool
		stopped                bool // because of another login
		res                    quota.Result
	}{
		{name: "the first one", res: reading, after: "b"},
		{name: "the same one", pin: "b", res: reading, after: "b"},
		{name: "another one", pin: "a", res: reading, after: "a", code: codeChanged},
		{name: "one without a name", pin: "a", res: unnamed, after: "a", code: codeNoSubject},
		{name: "never named", res: unnamed},
		{name: "another one that the owner agreed to", pin: "a", renew: true, res: reading, after: "b", another: true},
		{name: "the same one, turned off and on", pin: "b", renew: true, res: reading, after: "b"},
		{name: "the first one after another login", stopped: true, res: reading, after: "b", another: true},
		{name: "one without a name after another login", stopped: true, res: unnamed, another: true},
		{name: "a failure after another login", stopped: true, res: quota.Result{Code: "timeout"}, code: "timeout"},
		{name: "a failure says nothing", pin: "a", renew: true, res: quota.Result{Code: "timeout"}, after: "a", code: "timeout"},
		{name: "another one on rate limit", pin: "a", res: quota.Result{Subject: "b", Code: "rate_limited"}, after: "a", code: codeChanged},
	} {
		slot := &quotaSlot{Pin: tc.pin, Renew: tc.renew, Another: tc.stopped}
		res, another := slot.sameSubject(tc.res)
		if slot.Pin != tc.after || another != tc.another || res.Code != tc.code || tc.code != "" && len(res.Observations) != 0 {
			t.Errorf("%s: %q %v %+v", tc.name, slot.Pin, another, res)
		}
		if forgets := tc.stopped && !tc.another; slot.Another != forgets {
			t.Errorf("%s: what is on record stays of an earlier login: %v", tc.name, slot.Another)
		}
	}
}

func TestSuspendPersistsAfterContextCancellation(t *testing.T) {
	db := database(t)
	reg := registerAble(t, db, "acme", adapter.CapQuotaActive)
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	src := acmeSource()
	slot := &quotaSlot{Source: src, Enabled: true, Grant: grantOf(reg), Pin: "a"}
	if err := db.saveQuota(t.Context(), slot.quotaBinding, nil); err != nil {
		t.Fatal(err)
	}
	runner := &quotaRunner{store: db, slots: map[string]*quotaSlot{src.ID(): slot}, notify: func() {}}
	canceled, stop := context.WithCancel(t.Context())
	stop()
	if err := runner.suspend(canceled, slot); err != nil {
		t.Fatal(err)
	}
	r, err := db.Query(t.Context(), Request{Command: "discover"})
	if err != nil || len(r.Quota) != 1 || r.Quota[0].Enabled || r.Quota[0].Code != codeChanged {
		t.Fatalf("suspension lost on shutdown: %+v %v", r.Quota, err)
	}
}

func TestChangedSubjectAtShutdownSuspendsAcrossRestart(t *testing.T) {
	db := database(t)
	reg := registerAble(t, db, "acme", adapter.CapQuotaActive)
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	src := acmeSource()
	due := time.Now().UTC().Add(-time.Hour)
	seed := quotaBinding{Source: src, Enabled: true, Next: due, Grant: grantOf(reg), Pin: "a"}
	if err := db.saveQuota(t.Context(), seed, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	started, ended := make(chan struct{}, 1), make(chan error, 1)
	go func() {
		ended <- db.observeQuota(ctx, quotaOptions{adapter: func(_ context.Context, _ quota.Source, _ string) quota.Result {
			started <- struct{}{}
			cancel() // simulate shutdown racing with a completed changed-subject answer
			return quota.Result{Subject: "b", Observations: []meter.Observation{spent(1)}}
		}})
	}()
	<-started
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected runner exit: %v", err)
	}
	r, err := db.Query(t.Context(), Request{Command: "discover"})
	if err != nil || len(r.Quota) != 1 || r.Quota[0].Enabled || r.Quota[0].Code != codeChanged {
		t.Fatalf("shutdown dropped changed-subject suspension: %+v %v", r.Quota, err)
	}
	// Restarting after shutdown makes zero further online requests.
	restartCtx, stop := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer stop()
	var calls int
	_ = db.observeQuota(restartCtx, quotaOptions{adapter: func(_ context.Context, _ quota.Source, _ string) quota.Result {
		calls++
		return quota.Result{Subject: "b", Observations: []meter.Observation{spent(2)}}
	}})
	if calls != 0 {
		t.Fatalf("restarted runner made %d online call(s) after shutdown suspension", calls)
	}
}
