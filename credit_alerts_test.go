package main

import (
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

func creditAlertFixture(now time.Time) (index.Report, meter.Window) {
	source := quota.Source{Client: "codex", Subscription: "chatgpt", Account: meter.Hash("personal"), Profile: "personal-profile"}
	state := quota.State{Source: source, Enabled: true, Inventory: &quota.Inventory{
		Available: 1, AsOf: now, ResetType: "codexRateLimits", Expiries: []time.Time{now.Add(time.Hour)},
	}}
	report := index.Report{
		Settings: meter.Preferences{Notifications: true},
		Quota:    []quota.State{state},
		Sources:  []index.Source{{Client: source.Client, Profile: source.Profile, Status: "ready"}},
		Aliases:  map[string]string{source.Account: "个人"},
	}
	return report, meter.Window{Sample: source.Sample("codex", now, now.Add(time.Hour), 300, 80)}
}

func TestCreditHintRequiresMatchingFreshScope(t *testing.T) {
	now := time.Now().UTC()
	r, w := creditAlertFixture(now)
	r.Quota[0].Inventory.Expiries = nil
	if hint := creditHint(r, w, now); !strings.Contains(hint, "1 次") {
		t.Fatalf("hint for usable undated credit = %q", hint)
	}
	other := w
	other.Profile, other.Origin = "also-personal", "codex_log"
	if creditHint(r, other, now) == "" {
		t.Fatal("missing shared credit for same identified Codex account")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*index.Report, *meter.Window)
	}{
		{"disabled binding", func(r *index.Report, _ *meter.Window) { r.Quota[0].Enabled = false }},
		{"disabled source", func(r *index.Report, _ *meter.Window) { r.Sources[0].Status = "disabled" }},
		{"removed profile", func(r *index.Report, _ *meter.Window) { r.Sources = nil }},
		{"different account", func(_ *index.Report, w *meter.Window) { w.Account = meter.Hash("work") }},
		{"different profile", func(_ *index.Report, w *meter.Window) { w.Profile = "work-profile" }},
		{"different pool", func(_ *index.Report, w *meter.Window) { w.Pool = "other" }},
		{"stale window", func(_ *index.Report, w *meter.Window) { w.Stale = true }},
		{"stale credits", func(r *index.Report, _ *meter.Window) { r.Quota[0].Inventory.AsOf = now.Add(-time.Hour) }},
		{"expired credit", func(r *index.Report, _ *meter.Window) { r.Quota[0].Inventory.Expiries = []time.Time{now} }},
		{"invalidated inventory", func(r *index.Report, _ *meter.Window) { r.Quota[0].Inventory = nil }},
		{"different reset type", func(r *index.Report, _ *meter.Window) { r.Quota[0].Inventory.ResetType = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w := creditAlertFixture(now)
			tc.mutate(&r, &w)
			if hint := creditHint(r, w, now); hint != "" {
				t.Fatalf("unexpected hint %q", hint)
			}
		})
	}
}

func multiProfileCreditExpiryFixture(now time.Time) index.Report {
	r, _ := creditAlertFixture(now)
	state := r.Quota[0]
	expiry := now.Add(time.Hour)
	state.Inventory = &quota.Inventory{
		Available: 4, AsOf: now, ResetType: "codexRateLimits", Expiries: []time.Time{
			expiry, expiry, now.Add(24 * time.Hour), now.Add(24*time.Hour + time.Second),
		},
	}
	dup := state
	dup.Profile = "different-profile"
	work := dup
	work.Account = meter.Hash("work")
	work.Inventory = r.Quota[0].Inventory
	r.Quota = []quota.State{state, dup, work}
	r.Sources = append(r.Sources, index.Source{Client: "codex", Profile: dup.Profile, Status: "ready"})
	return r
}

func openCreditTestStore(t *testing.T, dir string) *index.Store {
	t.Helper()
	writer, err := index.Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	return writer
}

func TestCreditExpiryClaimsOncePerAccountAndExpiry(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	dir := t.TempDir()
	r := multiProfileCreditExpiryFixture(now)

	type sentAlert struct{ id, title, body string }
	var sent []sentAlert
	collect := func(id, title, body string) { sent = append(sent, sentAlert{id, title, body}) }
	claim := func(writer *index.Store, r index.Report, started, at time.Time) {
		t.Helper()
		if err := claimCreditAlerts(t.Context(), writer, r, creditAlertWindow{started: started, now: at}, collect); err != nil {
			t.Fatal(err)
		}
	}
	writer := openCreditTestStore(t, dir)
	t.Cleanup(func() { _ = writer.Close() })
	claim(writer, r, now.Add(time.Second), now.Add(time.Second))
	r.Settings.CreditNotifications = new(false)
	claim(writer, r, now, now)
	r.Settings.CreditNotifications = new(true)
	if len(sent) != 0 {
		t.Fatalf("alerts from pre-start captures or disabled settings: %+v", sent)
	}
	claim(writer, r, now, now)
	if len(sent) != 3 || !strings.Contains(sent[0].title, "个人") || !strings.Contains(sent[0].body, "2 次") ||
		sent[0].id == sent[1].id || sent[0].id == sent[2].id || sent[1].id == sent[2].id {
		t.Fatalf("unexpected expiry alerts: %+v", sent)
	}
	claim(writer, r, now, now)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openCreditTestStore(t, dir)
	defer func() { _ = reopened.Close() }()
	claim(reopened, r, now, now)
	if len(sent) != 3 {
		t.Fatalf("alerts repeated for an already claimed expiry: %+v", sent)
	}
}
