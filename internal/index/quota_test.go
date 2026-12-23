package index

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

func quotaFixture(t *testing.T, db *Store, client string) ([]Root, quota.Source) {
	t.Helper()
	root, err := canonicalRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := quota.Source{Client: client, Profile: profileID(client, root), Account: meter.Hash("account"), Subscription: "chatgpt"}
	if client == "claude" {
		src.Subscription = "claude"
	}
	if client == "opencode" {
		src.Subscription = "opencode-go"
		src.KeyEnv = "TOKENBIT_GO_KEY_TEST"
	}
	status := Status{Sources: []Source{{Client: client, Profile: src.Profile, Status: "ready"}}}
	if err := db.commit(t.Context(), nil, status, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	return []Root{{client, root}}, src
}

func TestQuotaCommitFailureAndSeparation(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "codex")
	now := time.Now().UTC().Add(-time.Second)
	at := now.Add(-2 * time.Minute)
	reset := now.Add(time.Hour)
	a := src.Sample("codex", at, reset, 300, 50)
	b := src.Sample("codex", now, reset, 300, 85)
	b2 := src.Sample("codex", now, reset.Add(24*time.Hour), 10080, 31)
	if err := db.commit(t.Context(), nil, Status{Sources: []Source{{Client: src.Client, Profile: src.Profile, Status: "ready"}}}, meter.Preferences{Windows: []meter.Sample{a}}, true); err != nil {
		t.Fatal(err)
	}
	binding := quotaBinding{State: quota.State{Source: src, Enabled: true}, Pin: "private-synthetic-pin"}
	samples := []meter.Sample{b, b2}
	binding.Record(now, quota.Result{Samples: samples})
	if err := db.saveQuota(t.Context(), binding, samples); err != nil {
		t.Fatal(err)
	}
	readWindows := func(account string) Report {
		r, err := db.Query(t.Context(), Request{Command: "windows", Filter: Filter{Account: account}})
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(r)
		if strings.Contains(string(data), binding.Pin) {
			t.Fatal("pin exposed")
		}
		return r
	}
	r := readWindows(src.Account)
	if len(r.Quota) != 1 || len(r.Windows) != 2 || r.Windows[0].Stale || r.Windows[0].Rate != 0 || r.Windows[0].Origin != "codex_rpc" {
		t.Fatalf("%+v", r.Windows)
	}
	other := readWindows("other")
	if len(other.Windows) != 0 || len(other.Quota) != 0 {
		t.Fatal("cross-account leak")
	}
	now = now.Add(time.Second)
	b.AsOf = now
	binding.Record(now, quota.Result{Samples: []meter.Sample{b}})
	if err := db.saveQuota(t.Context(), binding, []meter.Sample{b}); err != nil {
		t.Fatal(err)
	}
	latest := readWindows(src.Account)
	if len(latest.Windows) != 2 || latest.Windows[0].Stale || latest.Windows[1].Reason != "window_unreported" {
		t.Fatal(latest.Windows)
	}
	binding.Record(now, quota.Result{Code: "rate_limited", RetryAfter: 10 * time.Minute})
	if err := db.saveQuota(t.Context(), binding, nil); err != nil {
		t.Fatal(err)
	}
	failed := readWindows(src.Account)
	if r.Checked != failed.Checked || failed.Revision <= r.Revision || !failed.Windows[0].Stale || failed.Windows[0].Reason != "rate_limited" || !failed.Windows[0].Reset.Equal(reset) || failed.Windows[0].Alert {
		t.Fatal(failed.Windows)
	}
	saved, err := db.bindings(t.Context())
	if err != nil || len(saved) != 1 || saved[0].Due(now.Add(time.Minute), true) {
		t.Fatal("backoff did not survive reload", err)
	}
}

func TestQuotaOptInCancellationAndIndependentWorkers(t *testing.T) {
	db := database(t)
	roots, src := quotaFixture(t, db, "codex")
	other := quota.Source{Client: "claude", Account: "two", Subscription: "claude", Profile: profileID("claude", roots[0].Path)}
	roots = append(roots, Root{"claude", roots[0].Path})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	actions, updated, calls := make(chan QuotaAction, 12), make(chan bool, 16), make(chan quota.Source, 8)
	fetch := func(s quota.Source, job context.Context, _, _, _ string) quota.Result {
		calls <- s
		if s.Client == "codex" {
			<-job.Done()
		}
		now := time.Now().UTC()
		return quota.Result{Samples: []meter.Sample{s.Sample("pool", now, now.Add(time.Hour), 300, 20)}}
	}
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{roots: roots, actions: actions, notify: func() { updated <- true }, fetch: fetch})
	actions <- QuotaAction{Refresh: true}
	actions <- QuotaAction{Enable: true, Source: src}
	waitQuotaSignal(t, ctx, updated, "no commit")
	if s := <-calls; s != src {
		t.Fatal(s)
	}
	actions <- QuotaAction{Refresh: true}
	actions <- QuotaAction{Enable: true, Source: other}
	waitQuotaSignal(t, ctx, updated, "no commit")
	waitQuotaSignal(t, ctx, updated, "no commit")
	if s := <-calls; s != other {
		t.Fatal(s)
	}
	actions <- QuotaAction{Source: src}
	waitQuotaSignal(t, ctx, updated, "no commit")
	actions <- QuotaAction{Source: other}
	waitQuotaSignal(t, ctx, updated, "no commit")
	if len(calls) != 0 {
		t.Fatal("repeat call during active request")
	}
	r, err := db.Query(ctx, Request{Command: "windows"})
	if err != nil || len(r.Windows) != 1 || r.Windows[0].Client != "claude" || !r.Windows[0].Stale {
		t.Fatalf("%v %+v", err, r.Windows)
	}
}

// Turning a check off and on is how the owner says that the login is mended.
func TestQuotaAsksAgainAtOnceAfterALogin(t *testing.T) {
	for code, asks := range map[string]bool{"unauthorized": true, "rate_limited": false} {
		db := database(t)
		roots, src := quotaFixture(t, db, "codex")
		refused := quotaBinding{Source: src, Enabled: true}
		refused.Record(time.Now(), quota.Result{Code: code, RetryAfter: time.Hour})
		if err := db.saveQuota(t.Context(), refused, nil); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		actions, updated, calls := make(chan QuotaAction, 2), make(chan bool, 16), make(chan quota.Source, 8)
		fetch := func(s quota.Source, _ context.Context, _, _, _ string) quota.Result {
			calls <- s
			now := time.Now().UTC()
			return quota.Result{Samples: []meter.Sample{s.Sample("pool", now, now.Add(time.Hour), 300, 20)}}
		}
		startQuotaObserver(t, ctx, cancel, db, quotaOptions{roots: roots, actions: actions, notify: func() { updated <- true }, fetch: fetch})
		sendQuotaAction(t, ctx, actions, QuotaAction{Source: src})
		waitQuotaSignal(t, ctx, updated, "not turned off")
		sendQuotaAction(t, ctx, actions, QuotaAction{Source: src, Enable: true})
		waitQuotaSignal(t, ctx, updated, "not turned on")
		if asks {
			waitQuotaSignal(t, ctx, updated, "not asked again")
		}
		if got := len(calls) == 1; got != asks {
			t.Errorf("%s: asked again is %v, want %v", code, got, asks)
		}
	}
}

type blockedQuotaCall struct {
	source  quota.Source
	release chan struct{}
}

func seedQueuedQuotaBindings(t *testing.T, db *Store, count int) ([]Root, quota.Source) {
	t.Helper()
	var roots []Root
	var first quota.Source
	for i := range count {
		path, err := canonicalRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		roots = append(roots, Root{"codex", path})
		src := quota.Source{Client: "codex", Profile: profileID("codex", path), Account: meter.Hash(fmt.Sprint(i)), Subscription: "chatgpt"}
		binding := quotaBinding{Source: src, Enabled: true}
		if i == 0 {
			first = src
		} else {
			binding.Next = time.Now().Add(time.Hour)
		}
		if err := db.saveQuota(t.Context(), binding, nil); err != nil {
			t.Fatal(err)
		}
	}
	return roots, first
}

func assertRefreshBindingsResult(t *testing.T, ctx context.Context, db *Store, expected int, disabled quota.Source) {
	t.Helper()
	bindings, err := db.bindings(ctx)
	if err != nil || len(bindings) != expected {
		t.Fatal(err, bindings)
	}
	for _, binding := range bindings {
		if binding.Source == disabled {
			if binding.Enabled || binding.Code != "disabled" || !binding.LastAttempt.IsZero() {
				t.Fatal("cancelled fetch updated the disabled binding", binding)
			}
		} else if binding.Code != "ok" || binding.LastSuccess.IsZero() {
			t.Fatal("refresh completed before persisting a result", binding)
		}
	}
}

func sendQuotaAction(t *testing.T, ctx context.Context, actions chan<- QuotaAction, action QuotaAction) {
	t.Helper()
	select {
	case actions <- action:
	case <-ctx.Done():
		t.Fatal("quota action was not received")
	}
}

func assertPendingChannel(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal(msg)
	default:
	}
}

func TestQuotaRefreshWaitsForInFlightAndQueuedBindings(t *testing.T) {
	db := database(t)
	roots, first := seedQueuedQuotaBindings(t, db, 5)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	calls, actions, updated := make(chan blockedQuotaCall, len(roots)), make(chan QuotaAction), make(chan struct{}, len(roots))
	fetch := func(src quota.Source, job context.Context, _, _, _ string) quota.Result {
		release := make(chan struct{})
		calls <- blockedQuotaCall{src, release}
		select {
		case <-release:
		case <-job.Done():
		}
		now := time.Now().UTC()
		return quota.Result{Samples: []meter.Sample{src.Sample("codex", now, now.Add(time.Hour), 300, 20)}}
	}
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{roots: roots, actions: actions, notify: func() { updated <- struct{}{} }, fetch: fetch})
	started := waitQuotaSignal(t, ctx, calls, "quota fetch did not start")
	if started.source != first {
		t.Fatalf("unexpected automatic fetch: %+v", started.source)
	}
	complete := make(chan struct{})
	sendQuotaAction(t, ctx, actions, QuotaAction{Refresh: true, Done: complete})
	active := []blockedQuotaCall{
		waitQuotaSignal(t, ctx, calls, "quota fetch did not start"),
		waitQuotaSignal(t, ctx, calls, "quota fetch did not start"),
		waitQuotaSignal(t, ctx, calls, "quota fetch did not start"),
	}
	disabled := active[0].source
	sendQuotaAction(t, ctx, actions, QuotaAction{Source: disabled})
	last := waitQuotaSignal(t, ctx, calls, "quota fetch did not start")
	assertPendingChannel(t, complete, "refresh completed with active jobs")
	for _, c := range active[1:] {
		close(c.release)
	}
	close(last.release)
	for range len(roots) - 1 {
		waitQuotaSignal(t, ctx, updated, "quota update did not commit")
	}
	sendQuotaAction(t, ctx, actions, QuotaAction{})
	assertPendingChannel(t, complete, "refresh completed before the automatic fetch")
	close(started.release)
	waitQuotaSignal(t, ctx, complete, "quota refresh did not complete")
	if len(calls) != 0 {
		t.Fatal("unexpected remaining calls", len(calls))
	}
	assertRefreshBindingsResult(t, ctx, db, len(roots), disabled)
}

func TestStatusLineRequiresGrantAndProfile(t *testing.T) {
	db := database(t)
	roots, src := quotaFixture(t, db, "claude")
	path := filepath.Join(roots[0].Path, "s.jsonl")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	input := fmt.Sprintf(`{"transcript_path":%q,"rate_limits":{"five_hour":{"used_percentage":22,"resets_at":%d}}}`, path, time.Now().Add(time.Hour).Unix())
	ingest := func(profile string) error {
		_, err := db.ClaudeStatus(t.Context(), roots, src.Account, profile, strings.NewReader(input))
		return err
	}
	if ingest(src.Profile) == nil {
		t.Fatal("unapproved relay")
	}
	b := quotaBinding{State: quota.State{Source: src, Enabled: true}}
	if err := db.saveQuota(t.Context(), b, nil); err != nil {
		t.Fatal(err)
	}
	if ingest("different") == nil {
		t.Fatal("wrong profile")
	}
	if err := ingest(src.Profile); err != nil {
		t.Fatal(err)
	}
}

func TestQuotaGoCredentialAliases(t *testing.T) {
	first := &quotaSlot{quotaBinding: quotaBinding{State: quota.State{Enabled: true, Source: quota.Source{Client: "opencode", KeyEnv: "TOKENBIT_GO_KEY_ONE"}}}}
	second := &quotaSlot{quotaBinding: quotaBinding{State: quota.State{Enabled: true, Source: quota.Source{Client: "opencode", KeyEnv: "TOKENBIT_GO_KEY_TWO"}}}}
	slots := map[string]*quotaSlot{"one": first, "two": second}
	t.Setenv(first.KeyEnv, "synthetic")
	t.Setenv(second.KeyEnv, "synthetic")
	firstPin, _ := quota.GoKeyFingerprint(t.Context(), first.Source, "")
	secondPin, _ := quota.GoKeyFingerprint(t.Context(), second.Source, "")
	if firstPin == "" || secondPin == "" || first.reserveGoKey(slots, firstPin) != "" || second.reserveGoKey(slots, secondPin) != "duplicate_credential" {
		t.Fatal("duplicate Go request allowed")
	}
	t.Setenv(first.KeyEnv, "rotated")
	rotated, _ := quota.GoKeyFingerprint(t.Context(), first.Source, "")
	if rotated == "" || first.reserveGoKey(slots, rotated) != "credential_changed" {
		t.Fatal("changed key accepted")
	}
}

func TestRemoteFailureFallsBackToFreshLog(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "codex")
	now := time.Now().UTC()
	reset := now.Add(2 * time.Hour)
	log := src.Sample("codex", now.Add(-2*time.Minute), reset, 300, 61)
	status := Status{Sources: []Source{{Client: src.Client, Profile: src.Profile, Status: "ready"}}}
	if err := db.commit(t.Context(), []change{{key: "log", windows: []meter.Sample{log}}}, status, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	b := quotaBinding{State: quota.State{Source: src, Enabled: true}}
	live := []meter.Sample{src.Sample("codex", now.Add(-time.Minute), reset, 300, 63)}
	b.Record(now, quota.Result{Samples: live})
	if err := db.saveQuota(t.Context(), b, live); err != nil {
		t.Fatal(err)
	}
	q := Request{Command: "windows", Now: now}
	r, err := db.Query(t.Context(), q)
	if err != nil || len(r.Windows) != 1 || r.Windows[0].Origin != "codex_rpc" || r.Windows[0].Rate != 0 {
		t.Fatal(err, r.Windows)
	}
	b.Record(now, quota.Result{Code: "network_error"})
	if err := db.saveQuota(t.Context(), b, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec("INSERT INTO metadata VALUES ('quota:broken','bad')"); err != nil {
		t.Fatal(err)
	}
	r, err = db.Query(t.Context(), q)
	if err != nil || !r.QuotaError || len(r.Windows) != 1 || r.Windows[0].Origin != "codex_log" || r.Windows[0].Remaining == nil || *r.Windows[0].Remaining != 39 || r.Windows[0].Stale || r.Quota[0].Code != "network_error" {
		t.Fatal(err, r.Windows)
	}
}
