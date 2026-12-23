package quota

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestAgyGroupsAndMissingReset(t *testing.T) {
	s := Source{Client: "antigravity-cli", Account: CurrentAgy, Profile: "main", Subscription: "google-ai-ultra"}
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	r := parseAgy([]byte(`{"response":"private","command":{"name":"usage","data":{"groups":[
 {"name":"Gemini Models","buckets":[{"window":"weekly","remaining_fraction":0.75,"reset_time":"2026-01-04T10:00:00Z"},{"name":"Five Hour Limit Remaining","remaining_fraction":0.25,"reset_time":"2026-01-02T16:00:00Z"}]},
 {"name":"Claude and GPT models","buckets":[{"window":"weekly","remaining_fraction":1},{"window":"five_hour","remaining_fraction":0}]}
 ]}}}`), s, now)
	if r.Code != "" || len(r.Samples) != 4 {
		t.Fatalf("%+v", r)
	}
	for i, sample := range r.Samples {
		w := meter.Forecast([]meter.Sample{sample}, time.Time{}, now)
		if w.Stale || w.Fixed || w.Risk || w.Alert || w.Remaining == nil || *w.Remaining != []float64{75, 25, 100, 0}[i] || w.Reset.IsZero() != (i >= 2) {
			t.Errorf("%+v", w)
		}
		if i >= 2 {
			data, _ := json.Marshal(w)
			if w.Reason != "reset_unreported" || w.Pool != "claude-gpt" || bytes.Contains(data, []byte("resets_at")) {
				t.Errorf("%s", data)
			}
		}
	}
	if !meter.Forecast(r.Samples[2:3], time.Time{}, now.Add(16*time.Minute)).Stale {
		t.Fatal("undated gauge never expired")
	}
	bad := parseAgy([]byte(`{"command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"weekly","remaining_fraction":2},{"window":"five_hour","remaining_fraction":0.8}]}]}}}`), s, now)
	if len(bad.Samples) != 1 || bad.Code != "partial_response" {
		t.Fatalf("%+v", bad)
	}
}

func TestRefreshSchedule(t *testing.T) {
	now := time.Now().UTC()
	state := State{Enabled: true, Source: Source{Client: "codex"}}
	if !state.Due(now, false) {
		t.Fatal("new binding should run")
	}
	good := state.Sample("codex", now, now.Add(time.Hour), 300, 51)
	state.Record(now, Result{Samples: []meter.Sample{good}})
	if state.Next.Sub(now) != 4*time.Minute || state.Due(now, true) || !state.Due(now.Add(20*time.Second), true) {
		t.Fatal(state)
	}
	state.Record(now, Result{Code: "rate_limited", RetryAfter: 12 * time.Minute})
	if state.Due(now.Add(10*time.Minute), true) || !state.Due(now.Add(12*time.Minute), false) || state.LastSuccess != now {
		t.Fatal(state)
	}
	now = state.Next
	state.Record(now, Result{Code: "network_error"})
	if state.Next.Sub(now) != time.Minute {
		t.Fatal(state)
	}
	now = state.Next
	state.Record(now, Result{Samples: []meter.Sample{state.Sample("codex", now, now.Add(20*time.Second), 300, 91)}})
	if state.Next.Sub(now) != 22*time.Second || state.Failures != 0 || !state.RetryAt.IsZero() {
		t.Fatal(state)
	}
}

// A key that OpenCode does not have yet is looked for locally, so it is found
// soon after the login however often it was missing.
func TestAMissingLoginIsLookedForEveryMinute(t *testing.T) {
	now := time.Now().UTC()
	state := State{Enabled: true, Client: "opencode"}
	for range 6 {
		state.Record(now, Result{Code: "go_active_unavailable"})
		if got := state.Next.Sub(now); got != time.Minute || !state.OwnerMends() {
			t.Fatal(got, state)
		}
		now = state.Next
	}
}

func TestGoCredentialChangeStopsBeforeNetwork(t *testing.T) {
	s := Source{Client: "opencode", KeyEnv: "TOKENBIT_GO_KEY_TEST"}
	t.Setenv(s.KeyEnv, "first-synthetic")
	pin, code := GoKeyFingerprint(t.Context(), s, "")
	if code != "" || pin == "" {
		t.Fatal("fixture key was not pinned")
	}
	t.Setenv(s.KeyEnv, "second-synthetic")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r := s.Read(ctx, "", "", pin); r.Code != "credential_changed" {
		t.Fatalf("%+v", r)
	}
}

func TestStateNextDuePreventsBusySpin(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	if !((State{Enabled: false}).NextDue(now).IsZero()) {
		t.Fatal("disabled state scheduled a wakeup")
	}
	// RetryAt in the future with Next zero or in the past must wake at RetryAt.
	retryAt := now.Add(2 * time.Minute)
	state := State{Enabled: true, Next: now.Add(-time.Minute), RetryAt: retryAt}
	if got := state.NextDue(now); !got.Equal(retryAt) {
		t.Fatalf("NextDue with stale Next = %v, want %v", got, retryAt)
	}
	state.Next = time.Time{}
	if got := state.NextManualDue(now); !got.Equal(retryAt) {
		t.Fatalf("NextManualDue with zero Next = %v, want %v", got, retryAt)
	}
	// Manual refresh obeys the 15s cooldown when Next is farther out.
	state = State{Enabled: true, LastAttempt: now.Add(-5 * time.Second), Next: now.Add(4 * time.Minute)}
	if got, want := state.NextManualDue(now), now.Add(10*time.Second); !got.Equal(want) {
		t.Fatalf("NextManualDue cooldown = %v, want %v", got, want)
	}
	if got := state.NextDue(now); !got.Equal(state.Next) {
		t.Fatalf("NextDue automatic = %v, want %v", got, state.Next)
	}
}
