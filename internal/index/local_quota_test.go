package index

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

func triggerQuotaRefresh(t *testing.T, ctx context.Context, actions chan<- QuotaAction, msg string) {
	t.Helper()
	done := make(chan struct{})
	actions <- QuotaAction{Refresh: true, Done: done}
	waitQuotaSignal(t, ctx, done, msg)
}

func TestCodexAutomaticRefreshUsesLocalFirst(t *testing.T) {
	db := database(t)
	roots, src := quotaFixture(t, db, "codex")
	now := time.Now().UTC().Truncate(time.Second)
	at, reset := now.Add(-time.Minute), now.Add(90*time.Second)
	// The process starts with an empty index. Only the on-disk log knows the window.
	data := `{"type":"session_meta","payload":{"id":"local","creator_account_id":"account","account_scoped":true}}` + "\n" +
		fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"window_minutes":300,"used_percent":91,"resets_at":%d}}}}`+"\n", at.Format(time.RFC3339), reset.Unix())
	writeProfileFixture(t, filepath.Join(roots[0].Path, "sessions", "local.jsonl"), data)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	actions, ready, updated, calls := make(chan QuotaAction, 2), make(chan struct{}), make(chan struct{}, 8), make(chan bool, 4)
	fetch := func(quota.Source, context.Context, string, string, string) quota.Result {
		calls <- true
		return quota.Result{Code: "network_error"}
	}
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{roots: roots, actions: actions, ready: ready, notify: func() { updated <- struct{}{} }, fetch: fetch})
	actions <- QuotaAction{Source: src, Enable: true}
	waitQuotaSignal(t, ctx, updated, "no update")
	imported := make(chan error, 1)
	go func() { imported <- db.Observe(ctx, roots, ready, nil, func() {}) }()
	t.Cleanup(func() {
		cancel()
		if err := <-imported; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("Observe error: %v", err)
		}
	})
	waitQuotaSignal(t, ctx, updated, "no update")
	r, err := db.Query(ctx, Request{Command: "windows"})
	if err != nil || len(r.Quota) != 1 || len(calls) != 0 {
		t.Fatal(err, r.Quota, len(calls))
	}
	q := r.Quota[0]
	if !q.LocalAsOf.Equal(at) || !q.Next.Equal(reset) || !q.LastAttempt.IsZero() || !q.LastSuccess.IsZero() || q.Code != "local" {
		t.Fatal(q)
	}
	start := time.Now()
	triggerQuotaRefresh(t, ctx, actions, "manual refresh did not complete")
	r, err = db.Query(ctx, Request{Command: "windows"})
	if err != nil || len(calls) != 1 || r.Quota[0].Code != "network_error" || r.Quota[0].LastAttempt.Before(start) || !r.Quota[0].LocalAsOf.IsZero() || len(r.Windows) != 1 || r.Windows[0].Stale || r.Windows[0].Origin != "codex_log" {
		t.Fatal(err, r.Windows, r.Quota)
	}
	triggerQuotaRefresh(t, ctx, actions, "refresh did not complete during backoff")
	if got, err := db.Query(ctx, Request{Command: "windows"}); err != nil || got.Revision != r.Revision || len(calls) != 1 {
		t.Fatalf("refresh ran during backoff: revision %d, calls %d, error %v", got.Revision, len(calls), err)
	}
}

func TestClaudeDesktopOrganizationScope(t *testing.T) {
	db := database(t)
	now := time.Now().UTC()
	src := quota.Source{Client: "claude", Account: "org-" + meter.Hash("organization"), Subscription: "claude"}
	// Even a manually assigned account with the same label does not make
	// an organization snapshot interchangeable with a personal reading.
	individual := src.Sample("claude", now.Add(-time.Minute), now.Add(time.Hour), 300, 80)
	organization := src.Sample("claude", now, time.Time{}, 300, 40)
	organization.Client = "claude-desktop"
	organization.Origin = "claude_history"
	organization.Fixed = false
	err := db.commit(t.Context(), []change{{key: "history", windows: []meter.Sample{organization}}}, Status{}, meter.Preferences{Windows: []meter.Sample{individual}}, true)
	if err != nil {
		t.Fatal(err)
	}
	r, err := db.Query(t.Context(), Request{Command: "windows", Now: now})
	if err != nil || len(r.Windows) != 2 {
		t.Fatal(err, r.Windows)
	}
	if r.Windows[0].Origin != "local_import" || r.Windows[1].Origin != "claude_history" || !r.Windows[1].Reset.IsZero() || r.Windows[1].Rate != 0 {
		t.Fatal("merged independent sources", r.Windows)
	}
}

func TestLocalCodexNeedsMatchingCoverage(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "codex")
	now := time.Now().UTC()
	at := now.Add(-time.Minute)
	reset := now.Add(time.Hour)
	b := quotaBinding{State: quota.State{Source: src, Enabled: true}}
	log := src.Sample("codex", at, reset, 300, 30)
	check := func(src quota.Source, now time.Time, want bool) {
		t.Helper()
		q := b.State
		q.Source = src
		_, until, err := db.localCodex(t.Context(), q, now)
		if err != nil || until.After(now) != want {
			t.Fatal(src, now, until, err)
		}
	}
	if err := db.commit(t.Context(), nil, Status{}, meter.Preferences{Windows: []meter.Sample{log}}, true); err != nil {
		t.Fatal(err)
	}
	check(src, now, false)
	save(t, db, change{key: "log", windows: []meter.Sample{log}})
	check(src, now, true)
	check(src, now.Add(meter.WindowTTL), false)
	other := src
	other.Profile = "different"
	check(other, now, false)
	other = src
	other.Account = meter.Hash("another")
	check(other, now, false)
	before := at.Add(-time.Minute)
	live := []meter.Sample{src.Sample("codex", before, reset, 300, 25), src.Sample("codex", before, reset, 10080, 40)}
	b.Record(before, quota.Result{Samples: live})
	if err := db.saveQuota(t.Context(), b, live); err != nil {
		t.Fatal(err)
	}
	check(src, now, false)
	save(t, db, change{key: "log", windows: []meter.Sample{src.Sample("codex", at, reset, 10080, 50)}})
	check(src, now, true)
}

func TestConflictingCodexLogIsUnknown(t *testing.T) {
	for _, tc := range []struct {
		name        string
		used        float64
		resetOffset time.Duration
	}{
		{"different percentages", 40, 0},
		{"different resets", 70, time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database(t)
			_, src := quotaFixture(t, db, "codex")
			at := instant
			now := at.Add(time.Minute)
			reset := now.Add(time.Hour)
			status := Status{Sources: []Source{{Client: src.Client, Profile: src.Profile, Status: "ready"}}}
			logs := []change{
				{key: "first", windows: []meter.Sample{src.Sample("codex", at.Add(-time.Minute), reset, 300, 65), src.Sample("codex", at, reset, 300, 70)}},
				{key: "second", windows: []meter.Sample{src.Sample("codex", at, reset.Add(tc.resetOffset), 300, tc.used)}},
			}
			if err := db.commit(t.Context(), logs, status, meter.Preferences{}, false); err != nil {
				t.Fatal(err)
			}
			state := quota.State{Source: src, Enabled: true}
			if observed, until, err := db.localCodex(t.Context(), state, now); err != nil || !observed.IsZero() || !until.IsZero() {
				t.Fatal("conflicting observations deferred refresh", observed, until, err)
			}
			r, err := db.Query(t.Context(), Request{Command: "windows", Now: now})
			if err != nil || len(r.Windows) != 1 {
				t.Fatal(err, r.Windows)
			}
			w := r.Windows[0]
			if w.Reason != "ambiguous_window" || !w.Stale || w.Risk || w.Alert || w.Exhaust != nil || w.Used != nil || w.Remaining != nil ||
				!w.AsOf.Equal(at) || w.Origin != "codex_log" || w.Account != src.Account || w.Key == "" {
				t.Fatalf("expected unresolved window, got %+v", w)
			}
			if tc.resetOffset == 0 && !w.Reset.Equal(reset) || tc.resetOffset != 0 && !w.Reset.IsZero() {
				t.Fatal("incorrect reset for unresolved window", w.Reset)
			}
		})
	}
}

func TestCodexExactObservationTimeControlsRPCPreference(t *testing.T) {
	for _, tc := range []struct {
		name      string
		logOffset time.Duration
		logUsed   float64
		logCovers bool
		showLog   bool
	}{
		{"equal readings", 0, 30, true, false},
		{"contradictory tie", 0, 100, false, false},
		{"newer in the same millisecond", time.Microsecond, 100, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database(t)
			_, src := quotaFixture(t, db, "codex")
			at := instant
			now := at.Add(time.Minute)
			reset := now.Add(time.Hour)
			log := src.Sample("codex", at.Add(tc.logOffset), reset, 300, tc.logUsed)
			status := Status{Sources: []Source{{Client: src.Client, Profile: src.Profile, Status: "ready"}}}
			if err := db.commit(t.Context(), []change{{key: "log", windows: []meter.Sample{log}}}, status, meter.Preferences{}, false); err != nil {
				t.Fatal(err)
			}
			b := quotaBinding{State: quota.State{Source: src, Enabled: true}}
			live := []meter.Sample{src.Sample("codex", at, reset, 300, 30)}
			b.Record(at, quota.Result{Samples: live})
			if err := db.saveQuota(t.Context(), b, live); err != nil {
				t.Fatal(err)
			}
			if observed, until, err := db.localCodex(t.Context(), b.State, now); err != nil || until.After(now) != tc.logCovers || tc.logCovers && !observed.Equal(log.AsOf) {
				t.Fatal("wrong local coverage", observed, until, err)
			}
			r, err := db.Query(t.Context(), Request{Command: "windows", Now: now})
			if err != nil || len(r.Windows) != 1 {
				t.Fatal(err, r.Windows)
			}
			w := r.Windows[0]
			want, origin := 70.0, "codex_rpc"
			if tc.showLog {
				want, origin = 100-tc.logUsed, "codex_log"
			}
			if w.Stale || w.Origin != origin || w.Remaining == nil || *w.Remaining != want {
				t.Fatalf("expected %s with %.0f%% remaining, got %+v", origin, want, w)
			}
		})
	}
}

func TestClaudeDesktopIsolatedHistory(t *testing.T) {
	db := database(t)
	root := t.TempDir()
	roots := []Root{{"claude-desktop", root}}
	src := filepath.Join(root, "plan-usage-history.json")
	now := time.Now().UTC().Truncate(time.Millisecond)
	org := "00000000-0000-4444-8888-222222222222"
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(src, fmt.Sprintf(`{"version":2,"samples":[{"t":%d,"org":%q,"u":{"fh":0,"sd":85}}]}`, now.UnixMilli(), org))
	write(filepath.Join(root, "unrelated.json"), "invalid")
	a := scanner{store: db, states: map[string]stream{}, notify: func() {}}
	scan := func() Report {
		t.Helper()
		files := a.scan(roots)
		if len(files) > 1 || len(a.watchDirs) != 0 {
			t.Fatal("broad desktop scan")
		}
		if err := a.update(t.Context(), files, true); err != nil {
			t.Fatal(err)
		}
		r, err := db.Query(t.Context(), Request{Command: "windows", Now: now})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := scan()
	if len(r.Windows) != 2 || r.Windows[0].Remaining == nil || *r.Windows[0].Remaining != 15 || r.Windows[1].Remaining == nil || *r.Windows[1].Remaining != 100 {
		t.Fatal(r.Windows)
	}
	for _, w := range r.Windows {
		if w.Stale || w.Risk || w.Alert || w.Fixed || w.Reason != "reset_unreported" || !w.Reset.IsZero() || w.Origin != "claude_history" || w.Account != "org-"+meter.Hash(org) || w.Profile != r.Sources[0].Profile {
			t.Fatal(w)
		}
	}
	data, _ := json.Marshal(r)
	if strings.Contains(string(data), org) {
		t.Fatal("organization UUID persisted")
	}
	write(src, `{"version":2,"samples":[`)
	if failed := scan(); failed.Sources[0].Failed != 1 || len(failed.Windows) != 2 || !failed.Windows[0].Stale || failed.Windows[0].Reason != "history_unavailable" {
		t.Fatal("bad replacement erased snapshot")
	}
	write(src, fmt.Sprintf(`{"version":2,"samples":[{"t":%d,"org":%q,"u":{"fh":7}}]}`, now.Add(-time.Hour).UnixMilli(), org))
	if old := scan(); len(old.Windows) != 1 || !old.Windows[0].Stale || old.Windows[0].Remaining == nil || *old.Windows[0].Remaining != 93 {
		t.Fatal(old.Windows)
	}
	write(filepath.Join(db.dir, meter.PreferencesFile), `{"disabled":["claude"]}`)
	if off := scan(); off.Sources[0].Status != "disabled" || off.Windows[0].Reason != "profile_inactive" {
		t.Fatal(off.Sources, off.Windows)
	}
}

func TestClaudeRejectionUpgradeAndReplay(t *testing.T) {
	db := database(t)
	root := t.TempDir()
	path := filepath.Join(root, "session.jsonl")
	file := file{client: "claude", path: path, key: "transcript", profile: "claude-profile"}
	now := time.Now().UTC().Truncate(time.Second)
	record := func(period string, at time.Time) string {
		return fmt.Sprintf(`{"type":"assistant","isApiErrorMessage":true,"sessionId":"fixture-secret","timestamp":%q,"message":{"model":"<synthetic>"},"quotaLimits":{"status":"rejected","rateLimitType":%q,"resetsAt":%d,"overageResetsAt":1}}`+"\n", at.Format(time.RFC3339), period, at.Add(time.Hour).Unix())
	}
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	text := record("five_hour", now.Add(-3*time.Hour))
	write(text)
	first, e := readChange(t.Context(), file, stream{}, nil)
	if e != nil || len(first.events) != 0 || len(first.state.Rejections) != 1 {
		t.Fatal(e, first)
	}
	// The old index has a valid byte cursor, but no quota evidence.
	old := first.state
	old.Rejections = nil
	old.ClaudeLimitsRead = false
	ch, e := readChange(t.Context(), file, old, nil)
	if e != nil || ch == nil || ch.replace || len(ch.events) != 0 || len(ch.state.Rejections) != 1 || ch.state.Cursor.Offset != old.Cursor.Offset {
		t.Fatal(e, ch)
	}
	save(t, db, *ch)
	states, e := db.load(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	if repeat, e := readChange(t.Context(), file, states[file.key], nil); e != nil || repeat != nil {
		t.Fatal(e, repeat)
	}
	more := record("five_hour", now.Add(-time.Minute)) + record("seven_day", now) + record("seven_day_overage_included", now) + record("wrong", now)
	write(text + more)
	add, e := readChange(t.Context(), file, states[file.key], nil)
	if e != nil || add.replace || len(add.state.Rejections) != 4 {
		t.Fatal(e, add)
	}
	save(t, db, *add)
	query := func(command string, f Filter) Report {
		t.Helper()
		r, e := db.Query(t.Context(), Request{Command: command, Filter: f, Now: now})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	all := query("discover", Filter{})
	if len(all.Rejections) != 4 || !all.Rejections[3].ResetPassed || len(all.Windows) != 0 {
		t.Fatal(all.Rejections)
	}
	if data, _ := json.Marshal(all); strings.Contains(string(data), "fixture-secret") {
		t.Fatal("raw session identity")
	}
	latest := query("windows", Filter{Client: "claude"})
	if len(latest.Rejections) != 3 || latest.Rejections[2].ResetPassed || latest.Rejections[0].Account != "unknown" {
		t.Fatal(latest.Rejections)
	}
	for _, f := range []Filter{{Account: "another"}, {Profile: "other"}, {Client: "codex"}, {Subscription: "chatgpt"}} {
		if len(query("windows", f).Rejections) != 0 {
			t.Fatal("cross-scope denial", f)
		}
	}
	if r := query("usage", Filter{}); len(r.Rejections) != 0 || r.Totals.Count != 0 {
		t.Fatal("synthetic charge")
	}
	write(strings.Replace(text, `"rejected"`, `"allowed"`, 1))
	replacement, e := readChange(t.Context(), file, add.state, nil)
	if e != nil || !replacement.replace {
		t.Fatal(e, replacement)
	}
	save(t, db, *replacement)
	if len(query("windows", Filter{}).Rejections) != 0 {
		t.Fatal("old limit survived replacement")
	}
}

func TestOfflineLastKnownWithoutUsageInference(t *testing.T) {
	for _, src := range []quota.Source{
		{Client: "opencode", Profile: "go-profile", Account: "go-default", Subscription: "opencode-go", KeyEnv: "TOKENBIT_GO_KEY"},
		{Client: "antigravity-cli", Profile: "agy-profile", Account: quota.CurrentAgy, Subscription: "google-ai-ultra"},
	} {
		t.Run(src.Client, func(t *testing.T) {
			db := database(t)
			status := Status{Sources: []Source{{Client: src.Client, Profile: src.Profile, Status: "ready"}}}
			ev := event("usage", 1000, 400)
			ev.Client, ev.Profile = src.Client, src.Profile
			if err := db.commit(t.Context(), []change{{key: "usage-log", events: []meter.Event{ev}}}, status, meter.Preferences{}, false); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			q := Request{Command: "windows", Now: now}
			r, err := db.Query(t.Context(), q)
			if err != nil || len(r.Windows) != 0 {
				t.Fatal("usage invented quota", r.Windows, err)
			}
			at := now.Add(-time.Minute)
			last := src.Sample("pool", at, now.Add(time.Minute), 300, 27)
			b := quotaBinding{State: quota.State{Source: src, Enabled: true}}
			for _, res := range []quota.Result{{Samples: []meter.Sample{last}}, {Code: "network_error"}} {
				b.Record(now, res)
				if err := db.saveQuota(t.Context(), b, res.Samples); err != nil {
					t.Fatal(err)
				}
			}
			// An offline CLI opened after the reset must not show restored quota.
			reader, err := Open(db.dir, false)
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			for _, when := range []time.Time{now, last.Reset.Add(time.Second)} {
				q.Now = when
				r, err = reader.Query(t.Context(), q)
				if err != nil || len(r.Windows) != 1 {
					t.Fatal(err, r.Windows)
				}
				w := r.Windows[0]
				if !w.Stale || w.Alert || w.Risk || w.Reason != "network_error" || w.Remaining == nil || *w.Remaining != 73 || !w.AsOf.Equal(at) || !w.Reset.Equal(last.Reset) {
					t.Fatal(w)
				}
			}
		})
	}
}
