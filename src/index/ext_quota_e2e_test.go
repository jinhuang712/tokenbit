package index

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// extDesk is the world of the synthetic adapter with the two loops that the
// desktop runs beside the scan of the logs. The service that the adapter asks
// online counts how often somebody knocks.
type extDesk struct {
	*extWorld
	actions chan QuotaAction
	knocks  atomic.Int32
	stop    func() // of the last run
}

func newExtDesk(t *testing.T, how string) *extDesk {
	t.Helper()
	d := &extDesk{extWorld: newExtWorld(t), actions: make(chan QuotaAction, 8)}
	service, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	go func() {
		for {
			conn, err := service.Accept()
			if err != nil {
				return
			}
			d.knocks.Add(1)
			_ = conn.Close()
		}
	}()
	writeProfileFixture(t, filepath.Join(d.home, ".synth", "service"), service.Addr().String())
	d.quotas(how)
	return d
}

func (d *extDesk) quotas(how string) {
	d.t.Helper()
	writeProfileFixture(d.t, filepath.Join(d.home, ".synth", "quota"), how)
}

// run starts both loops, and ends them with the test or before.
func (d *extDesk) run() (stop func()) {
	d.t.Helper()
	ctx, cancel := context.WithCancel(d.t.Context())
	ended := make(chan error, 2)
	go func() { ended <- d.db.RunAdapters(ctx, nil, nil) }()
	go func() { ended <- d.db.ObserveQuota(ctx, nil, d.actions, nil, nil) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		for range 2 {
			if err := <-ended; !errors.Is(err, context.Canceled) {
				d.t.Error("a loop ended by itself:", err)
			}
		}
	}
	d.t.Cleanup(stop)
	d.stop = stop
	return stop
}

// refresh asks every check that is on, and waits for the answers.
func (d *extDesk) refresh() {
	d.t.Helper()
	done := make(chan struct{})
	d.actions <- QuotaAction{Refresh: true, Done: done}
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		d.t.Fatal("the refresh never ends")
	}
}

func (d *extDesk) desktop() Report {
	d.t.Helper()
	return d.query(Request{Command: "discover", Desktop: true})
}

// offer finds the quota that is asked with the login of a client.
func (d *extDesk) offer(client string) QuotaOfferView {
	d.t.Helper()
	list := d.desktop().QuotaOffers
	i := slices.IndexFunc(list, func(o QuotaOfferView) bool { return o.Client == client })
	if i < 0 {
		d.t.Fatalf("no offer of %s in %+v", client, list)
	}
	return list[i]
}

func (d *extDesk) state(client string) quota.State {
	d.t.Helper()
	list := d.desktop().Quota
	i := slices.IndexFunc(list, func(s quota.State) bool { return s.Client == client })
	if i < 0 {
		return quota.State{}
	}
	return list[i]
}

func (d *extDesk) turnOn(client string) {
	d.t.Helper()
	d.actions <- d.offer(client).TurnOn()
	eventually(d.t, "the first answer for "+client, func() bool { return d.state(client).Code == "ok" })
}

const synthIDE = "ext.synth.ide"

// Discovering a quota and asking for it are two things.
func TestNobodyIsAskedBeforeTheOwnerAgrees(t *testing.T) {
	d := newExtDesk(t, "all")
	d.install()
	d.run()
	eventually(t, "the adapter looks", func() bool { return len(d.desktop().QuotaOffers) == 1 && len(d.desktop().Windows) == 1 })
	d.refresh()
	d.sync()
	if n := d.knocks.Load(); n != 0 {
		t.Fatal("somebody was asked", n, "times")
	}
	offer := d.offer(synthIDE)
	if offer.Adapter != "synth" || offer.Subscription != "ext.synth.pro" || !offer.Available || offer.Enabled || offer.LocalOnly || offer.BlockedReason != "" {
		t.Fatalf("%+v", offer)
	}
	r := d.desktop()
	if len(r.Quota) != 0 || !slices.ContainsFunc(r.Found, func(f Found) bool { return f.Subscription == "ext.synth.pro" && !f.Seen }) {
		t.Fatalf("%+v %+v", r.Quota, r.Found)
	}
	// What lies in files needs no consent, and is of another origin.
	if w := r.Windows[0]; w.Origin != "adapter_usage" || *w.Remaining != 75 || len(r.Observations) != 4 {
		t.Fatalf("%+v %+v", w, r.Observations)
	}
}

func TestASwitchBringsEveryKindOfReading(t *testing.T) {
	d := newExtDesk(t, "all")
	d.install()
	d.run()
	d.waitOffer()
	d.turnOn(synthIDE)
	if n := d.knocks.Load(); n != 1 {
		t.Fatal("asked", n, "times")
	}
	if !d.offer(synthIDE).Enabled {
		t.Fatal("the offer does not say that it is on")
	}
	if s := d.state(synthIDE); s.Adapter != "synth" || s.Failures != 0 || s.Next.Sub(s.LastAttempt) != 4*time.Minute || s.LastSuccess.IsZero() {
		t.Fatalf("%+v", s)
	}
	for _, command := range []string{"windows", "discover"} {
		r := d.query(Request{Command: command, Subscription: "ext.synth.pro"})
		if len(r.Windows) != 1 || r.Windows[0].Origin != "adapter:synth" || r.Windows[0].Stale || *r.Windows[0].Remaining != 50 {
			t.Fatalf("%s: %+v", command, r.Windows)
		}
		d.wantEveryKind(r.Observations)
	}
	for _, other := range []Filter{{Subscription: "claude"}, {Client: "opencode"}, {Account: "somebody"}} {
		if r := d.query(Request{Command: "windows", Filter: other}); len(r.Observations)+len(r.Windows)+len(r.Quota) != 0 {
			t.Fatalf("%+v shows %+v", other, r.Observations)
		}
	}
	d.wantNoSecrets()
}

func (d *extDesk) wantEveryKind(list []ObservationView) {
	d.t.Helper()
	of := map[string]ObservationView{}
	for _, v := range list {
		if v.Stale || v.Reason != "" {
			d.t.Fatalf("%+v is stale", v)
		}
		of[string(v.Kind)+" "+v.Pool] = v
	}
	wallet, budget, resets := of["balance wallet"], of["budget monthly"], of["inventory resets"]
	if len(list) != 4 || wallet.Currency != "CNY" || *wallet.RemainingAmount != 86.5 || *wallet.TotalAmount != 100 || wallet.Origin != "adapter:synth" {
		d.t.Fatalf("%+v", list)
	}
	if *budget.UsedPercent != 70 || *budget.LimitAmount != 60 || budget.Reset.IsZero() || *resets.Available != 2 || len(resets.Expiries) != 1 {
		d.t.Fatalf("%+v", list)
	}
}

// adapterEnd is a way in which the consent for an adapter can end, and how the
// adapter comes back.
type adapterEnd struct {
	name, code string
	end, again func(d *extDesk, reg adapter.RegisteredAdapter)
}

func adapterEnds() []adapterEnd {
	install := func(d *extDesk, _ adapter.RegisteredAdapter) { d.install() }
	return []adapterEnd{
		{
			name: "off and on", code: "adapter_disabled",
			end:   func(d *extDesk, reg adapter.RegisteredAdapter) { d.must(adapter.DisableAdapter(d.db.dir, reg.ID)) },
			again: func(d *extDesk, reg adapter.RegisteredAdapter) { d.must(adapter.EnableAdapter(d.db.dir, reg.ID)) },
		},
		{
			name: "changed and added again", code: "digest_mismatch", again: install,
			end: func(d *extDesk, reg adapter.RegisteredAdapter) {
				program(d.t, reg.Entrypoint[0], append(fileOf(d.t, reg.Entrypoint[0]), 'x'))
				if err := adapter.QueueScan(d.db.dir, reg.ID); err != nil {
					d.t.Fatal(err)
				}
			},
		},
		{
			name: "removed and added again", code: "adapter_removed", again: install,
			end: func(d *extDesk, reg adapter.RegisteredAdapter) { d.must(adapter.RemoveAdapter(d.db.dir, reg.ID)) },
		},
	}
}

// Neither a new start of the app nor a new look brings a consent back that has
// ended, and nothing of what was read goes with it.
func TestAConsentEndsWithTheAdapter(t *testing.T) {
	for _, tc := range adapterEnds() {
		t.Run(tc.name, func(t *testing.T) {
			d := newExtDesk(t, "all")
			reg := d.install()
			stop := d.run()
			d.waitOffer()
			d.turnOn(synthIDE)
			asked := d.knocks.Load()
			tc.end(d, reg)
			eventually(t, "the consent ends in the index", func() bool {
				all, err := d.db.bindings(t.Context())
				return err == nil && len(all) == 1 && !all[0].Enabled && all[0].Code == tc.code && all[0].Grant == ""
			})
			d.refresh()
			if sub, ok := d.wantOld().Catalog.Subscription("ext.synth.pro"); !ok || sub.Name.EN != "Synth Pro" {
				t.Fatal("the name is gone", sub)
			}
			tc.again(d, reg)
			d.waitOffer()
			d.refresh()
			stop()
			d.run() // as the next start of the app
			d.refresh()
			if n := d.knocks.Load(); n != asked || d.state(synthIDE).Enabled || d.offer(synthIDE).Enabled {
				t.Fatal("the check goes on by itself:", n-asked, "more times")
			}
			d.turnOn(synthIDE)
			if d.knocks.Load() != asked+1 {
				t.Fatal("the owner cannot turn it on again")
			}
		})
	}
}

// waitOffer waits until the adapter offers its quota, and could be asked.
func (d *extDesk) waitOffer() { d.waitOffers(1) }

// waitOffers also waits for the end of that turn, which reads the files last. A
// reading of theirs would else come after one of a check, and stand for the later.
func (d *extDesk) waitOffers(n int) {
	d.t.Helper()
	eventually(d.t, "the offers", func() bool {
		offers := d.desktop().QuotaOffers
		states, err := d.db.AdapterStates(d.t.Context())
		if err != nil || len(states) != 1 || len(offers) != n || len(states[0].LocalQuota) != n {
			return false
		}
		return !slices.ContainsFunc(offers, func(o QuotaOfferView) bool { return !o.Available }) &&
			!slices.ContainsFunc(states[0].LocalQuota, func(s LocalQuotaState) bool { return s.LastRead.IsZero() })
	})
}

// wantOld wants everything that the check read to be on record still, and none of
// it to pass for what holds now. What lay in files does not rest on it.
func (d *extDesk) wantOld() Report {
	d.t.Helper()
	r := d.query(Request{Command: "windows"})
	if len(r.Windows) != 1 || len(r.Observations) != 4 || r.Windows[0].Origin == "adapter:synth" && !r.Windows[0].Stale {
		d.t.Fatalf("%+v %+v", r.Windows, r.Observations)
	}
	for _, o := range r.Observations {
		if o.Origin == "adapter:synth" && (!o.Stale || o.Reason == "" || o.Reason == "expired") {
			d.t.Fatalf("%+v", o)
		}
	}
	kept, err := d.db.ExtObservations(d.t.Context())
	if err != nil {
		d.t.Fatal(err)
	}
	kept = slices.DeleteFunc(kept, func(o meter.Observation) bool {
		return o.Origin != "adapter:synth" || o.Kind == meter.ObservationWindow
	})
	if len(kept) != 3 { // the windows are kept as those of any other source
		d.t.Fatalf("what the check read is lost: %+v", kept)
	}
	return r
}

func (d *extDesk) must(_ adapter.RegisteredAdapter, err error) {
	d.t.Helper()
	if err != nil {
		d.t.Fatal(err)
	}
}

// While the app does not run, an adapter can go off and on without anybody who
// looks. The consent is for the adapter as it was, and has ended all the same.
func TestAConsentDoesNotSleepThroughAChange(t *testing.T) {
	d := newExtDesk(t, "")
	reg := d.install()
	stop := d.run()
	d.waitOffer()
	d.turnOn(synthIDE)
	stop()
	asked := d.knocks.Load()
	d.must(adapter.DisableAdapter(d.db.dir, reg.ID))
	if s := d.state(synthIDE); s.Enabled || s.Code != "adapter_disabled" || !s.Next.IsZero() {
		t.Fatalf("it is told as if it were on: %+v", s)
	}
	if o := d.offer(synthIDE); o.Available || o.BlockedReason != "adapter_disabled" {
		t.Fatalf("%+v", o)
	}
	d.must(adapter.EnableAdapter(d.db.dir, reg.ID))
	d.run()
	d.refresh()
	if d.knocks.Load() != asked || d.state(synthIDE).Enabled {
		t.Fatal("the check goes on by itself")
	}
}

// An adapter may ask with the login of a built-in tool. The quota is its own all
// the same, and everything that Tokenbit asks by itself stays as it was.
func TestAnAdapterAsksWithTheLoginOfABuiltInTool(t *testing.T) {
	d := newExtDesk(t, "all builtin")
	d.install()
	usage := event("m", 500, 0)
	usage.Client, usage.Connection, usage.Session = "opencode", "synth", "o"
	tool := Source{Client: "opencode", Profile: "main", Status: "ready", LastSuccess: time.Now()}
	if err := d.db.commit(t.Context(), []change{{key: "o", events: []meter.Event{usage}}}, Status{Sources: []Source{tool, {Client: "codex", Profile: "main", Status: "ready"}}}, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	d.run()
	d.waitOffers(2)
	d.turnOn("opencode")
	if n := d.knocks.Load(); n != 1 {
		t.Fatal("asked", n, "times: the other offer is not turned on")
	}
	if d.offer(synthIDE).Enabled || !d.offer("opencode").Enabled {
		t.Fatal("the wrong check is on")
	}
	r := d.desktop()
	for _, s := range r.Quota {
		if s.Adapter != "synth" || s.Subscription != "ext.synth.pro" {
			t.Fatalf("%+v", s)
		}
	}
	for _, s := range r.Sources {
		if s.Adapter == "" && s.WindowStatus != "no_account_snapshot" {
			t.Fatalf("a reading of the adapter passes for one of %s: %s", s.Client, s.WindowStatus)
		}
	}
	if !slices.ContainsFunc(r.Windows, func(w meter.Window) bool {
		return w.Client == "opencode" && w.Subscription == "ext.synth.pro" && !w.Stale && w.Origin == "adapter:synth"
	}) {
		t.Fatalf("%+v", r.Windows)
	}
	if got := d.query(Request{Command: "usage", Subscription: "ext.synth.pro", Inferred: true, Client: "opencode"}).Totals.Total; got != 500 {
		t.Fatal("the usage of the connection goes elsewhere", got)
	}
	if got := d.query(Request{Command: "usage", Subscription: "opencode-go", Inferred: true}).Totals.Total; got != 0 {
		t.Fatal("it went to OpenCode Go", got)
	}
	d.wantNoSecrets()
	d.wantNothingOfTheAdapter()
}

// wantNothingOfTheAdapter takes the adapter away. The profile of the tool goes on
// without it. What the adapter read with that does not, neither online nor from
// files.
func (d *extDesk) wantNothingOfTheAdapter() {
	t := d.t
	t.Helper()
	fresh := func() (all, fresh int, reasons []string) {
		r := d.query(Request{Command: "windows", Client: "opencode", Subscription: "ext.synth.pro"})
		for _, w := range r.Windows {
			all, reasons = all+1, append(reasons, w.Reason)
			if !w.Stale {
				fresh++
			}
		}
		for _, o := range r.Observations {
			all, reasons = all+1, append(reasons, o.Reason)
			if !o.Stale {
				fresh++
			}
		}
		slices.Sort(reasons)
		return all, fresh, slices.Compact(reasons)
	}
	if all, now, why := fresh(); all != 4 || now != 4 {
		t.Fatal(all, now, why)
	}
	d.must(adapter.DisableAdapter(d.db.dir, "synth"))
	if all, now, why := fresh(); all != 4 || now != 0 || !slices.Equal(why, []string{quota.AdapterDisabled}) {
		t.Fatal("an adapter that is off still reads:", all, now, why)
	}
	d.must(adapter.EnableAdapter(d.db.dir, "synth"))
	if all, now, why := fresh(); all != 4 || now != 4 { // the check stays off, and the files still hold
		t.Fatal("what lies in files does not hold any more:", all, now, why)
	}
	d.must(adapter.RemoveAdapter(d.db.dir, "synth"))
	if all, now, why := fresh(); all != 4 || now != 0 || !slices.Equal(why, []string{quota.AdapterRemoved}) {
		t.Fatal("an adapter that is gone still reads:", all, now, why)
	}
}

func TestAServiceThatHasHadEnoughIsLeftAlone(t *testing.T) {
	d := newExtDesk(t, "limited")
	d.install()
	d.run()
	d.waitOffer()
	d.actions <- d.offer(synthIDE).TurnOn()
	eventually(t, "the refusal", func() bool { return d.state(synthIDE).Code == "rate_limited" })
	s := d.state(synthIDE)
	if wait := s.RetryAt.Sub(s.LastAttempt); wait != 2*time.Minute || s.Failures != 1 || !s.Enabled {
		t.Fatalf("it waits %v: %+v", wait, s)
	}
	d.refresh()
	if n := d.knocks.Load(); n != 1 {
		t.Fatal("asked again at once", n)
	}
}

// Whoever signs in next has not agreed to anything, and must not see what the
// one before had left.
func TestAnotherLoginNeedsAnotherConsent(t *testing.T) {
	d := newExtDesk(t, "all")
	d.install()
	stop := d.run()
	d.waitOffer()
	d.turnOn(synthIDE)
	stop()
	d.quotas("all another")
	d.makeDue()
	d.run()
	eventually(t, "the change is noticed", func() bool { return d.state(synthIDE).Code == "account_changed" })
	d.wantOld()
	source := d.offer(synthIDE).Source()
	d.wantSuspended()
	d.turnOn(synthIDE)
	var kept int
	if err := d.db.db.QueryRowContext(t.Context(), "SELECT count(*) FROM windows WHERE file=?", "quota:"+source.ID()).Scan(&kept); err != nil || kept != 1 {
		t.Fatal("the readings of the login before stay", kept, err)
	}
	r := d.query(Request{Command: "discover"})
	if data, err := json.Marshal(r); err != nil || strings.Contains(string(data), "grant") || strings.Contains(string(data), "pin") {
		t.Fatal("the answer tells what only the app needs", err)
	}
}

// wantSuspended wants nobody to be asked about another login, however much time
// goes by, until the owner agrees to it.
func (d *extDesk) wantSuspended() {
	d.t.Helper()
	asked := d.knocks.Load()
	d.refresh()
	d.stop()
	d.makeDue()
	d.run()
	d.refresh()
	d.sync()
	d.refresh()
	all, err := d.db.bindings(d.t.Context())
	if err != nil || len(all) != 1 {
		d.t.Fatal(all, err)
	}
	if b := all[0]; b.Enabled || b.Grant != "" || b.Pin != "" || b.Code != "account_changed" {
		d.t.Fatalf("the check goes on: %+v", b)
	}
	if n := d.knocks.Load(); n != asked {
		d.t.Fatal("somebody was asked about another login", n-asked, "more times")
	}
	if s, o := d.state(synthIDE), d.offer(synthIDE); s.Enabled || !s.Stopped() || o.Enabled || !o.Available {
		d.t.Fatalf("%+v %+v", s, o)
	}
	for _, o := range d.query(Request{Command: "windows"}).Observations {
		if o.Origin == "adapter:synth" && o.Reason != "account_changed" {
			d.t.Fatalf("nobody learns why it is old: %+v", o)
		}
	}
}

// makeDue brings the next turn of every check forward.
func (d *extDesk) makeDue() {
	d.t.Helper()
	all, err := d.db.bindings(d.t.Context())
	if err != nil {
		d.t.Fatal(err)
	}
	for _, b := range all {
		b.Next, b.RetryAt, b.LastAttempt = time.Time{}, time.Time{}, time.Time{}
		if err := d.db.saveQuota(d.t.Context(), b, nil); err != nil {
			d.t.Fatal(err)
		}
	}
}
