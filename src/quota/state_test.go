package quota

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// No adapter can say that its reading came from one of the queries here.
func TestOriginsAreReserved(t *testing.T) {
	used := 1.0
	for _, client := range []string{"codex", "claude", "antigravity-cli", "opencode"} {
		o := meter.Observation{
			Kind: meter.ObservationWindow, Adapter: "acme", Client: "ext.acme.app", Subscription: "ext.acme.pro", Account: "me", Pool: "main",
			AsOf: time.Unix(1, 0), Minutes: 300, UsedPercent: &used,
		}
		if !o.Valid() {
			t.Fatal("a plain reading is refused")
		}
		if o.Origin = (Source{Client: client}).Origin(); o.Origin == "" || o.Valid() {
			t.Errorf("an adapter claims %q", o.Origin)
		}
	}
}

func acmeSource() Source {
	return Source{Adapter: "acme", Client: "opencode", Profile: "p", Account: "me", Subscription: "ext.acme.pro"}
}

// The grants of the owner are kept under these names since the first version.
func TestTheNameOfABuiltInCheckStays(t *testing.T) {
	built := Source{Client: "opencode", Profile: "p", Account: "go-default", Subscription: "opencode-go", KeyEnv: "TOKENBIT_GO_KEY"}
	if built.ID() != meter.Hash("opencode|p|go-default|opencode-go|TOKENBIT_GO_KEY") {
		t.Fatal(built.ID())
	}
	if data, err := json.Marshal(State{Source: built}); err != nil || bytes.Contains(data, []byte("adapter")) {
		t.Fatal(string(data), err)
	}
	mine, other := acmeSource(), acmeSource()
	other.Adapter, other.Subscription = "other", "ext.acme.pro"
	if mine.ID() == other.ID() || mine.ID() == (Source{Client: mine.Client, Profile: mine.Profile, Account: mine.Account, Subscription: mine.Subscription}).ID() {
		t.Fatal("two adapters share one check")
	}
}

func TestWhatAnAdapterCanBeAskedFor(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Source)
		valid  bool
	}{
		"the login of a built-in tool": {func(*Source) {}, true},
		"a login of its own":           {func(s *Source) { s.Client = "ext.acme.app" }, true},
		"a plan of Tokenbit's own":     {func(s *Source) { s.Subscription = "opencode-go" }, false},
		"a plan of another adapter":    {func(s *Source) { s.Subscription = "ext.other.pro" }, false},
		"no client":                    {func(s *Source) { s.Client = "nobody" }, false},
		"no profile":                   {func(s *Source) { s.Profile = "" }, false},
		"a path for an account":        {func(s *Source) { s.Account = "/me" }, false},
		"no name for an adapter":       {func(s *Source) { s.Adapter = "Acme.x" }, false},
		"a key of the environment":     {func(s *Source) { s.KeyEnv = "TOKENBIT_GO_KEY" }, false},
	} {
		s := acmeSource()
		if tc.change(&s); s.Valid() != tc.valid {
			t.Errorf("%s: %v", name, s.Valid())
		}
	}
	if o := acmeSource().Origin(); o != "adapter:acme" || meter.Label(o) != o {
		t.Error(o)
	}
}

func TestAnAdapterStandsInTheWayOfNobody(t *testing.T) {
	mine, login := acmeSource(), Source{Client: "opencode", Profile: "p", Account: OpenCodeLogin, Subscription: "opencode-go"}
	account := mine
	account.Account = "you"
	if !mine.Conflicts(mine) || mine.Conflicts(login) || login.Conflicts(mine) || mine.Conflicts(account) {
		t.Error("the checks of an adapter and of Tokenbit are not kept apart")
	}
	if mine.Asks("opencode") || !login.Asks("opencode") || login.Asks("codex") {
		t.Error("an adapter passes for Tokenbit")
	}
}

// What an adapter tells counts as an answer, also without a window.
func TestTheNextTurnOfAnAdapter(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	amount := func(v float64) *float64 { return &v }
	budget := meter.Observation{Kind: meter.ObservationBudget, AsOf: now, UsedAmount: amount(10), LimitAmount: amount(100), Reset: now.Add(time.Hour)}
	nearly, soon := budget, budget
	nearly.UsedAmount, soon.Reset = amount(95), now.Add(30*time.Second)
	for name, tc := range map[string]struct {
		res   Result
		code  string
		delay time.Duration
		retry bool
	}{
		"a balance":                {Result{Observations: []meter.Observation{{Kind: meter.ObservationBalance, AsOf: now, Remaining: amount(0)}}}, "ok", 4 * time.Minute, false},
		"a budget":                 {Result{Observations: []meter.Observation{budget}}, "ok", 4 * time.Minute, false},
		"one that is nearly used":  {Result{Observations: []meter.Observation{budget, nearly}}, "ok", time.Minute, false},
		"one that soon starts new": {Result{Observations: []meter.Observation{soon}}, "ok", 32 * time.Second, false},
		"an answer with a wish":    {Result{Observations: []meter.Observation{budget}, RetryAfter: time.Hour}, "ok", time.Hour, true},
		"nothing":                  {Result{}, "no_windows", 30 * time.Second, true},
		"a refusal":                {Result{Code: "rate_limited", RetryAfter: 2 * time.Minute}, "rate_limited", 2 * time.Minute, true},
	} {
		s := State{Source: acmeSource(), Enabled: true}
		s.Record(now, tc.res)
		if s.Code != tc.code || s.Next.Sub(now) != tc.delay || s.RetryAt.IsZero() == tc.retry || tc.code == "ok" && !s.LastSuccess.Equal(now) {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func TestOnlyTheAdapterItselfEndsAConsent(t *testing.T) {
	for code, want := range map[string]bool{AdapterDisabled: true, AdapterRemoved: true, AdapterChanged: true, AdapterCannot: true, "unauthorized": false, "adapter_timeout": false, "": false} {
		if Revokes(code) != want {
			t.Error(code)
		}
	}
}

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

// What Claude Code left on this computer is read as soon as the owner asks.
func TestAManualReadOfClaudeNeverWaits(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for client, waits := range map[string]bool{"claude": false, "codex": true} {
		state := State{Enabled: true, Client: client, LastAttempt: now.Add(-time.Second), Next: now.Add(29 * time.Second)}
		if state.Due(now, true) == waits || state.NextManualDue(now).Equal(now) == waits {
			t.Errorf("%s: due %v at %s", client, state.Due(now, true), state.NextManualDue(now))
		}
		if state.Due(now, false) || !state.NextDue(now).Equal(state.Next) {
			t.Errorf("%s is polled early", client)
		}
		state.Enabled = false
		if state.Due(now, true) || !state.NextManualDue(now).IsZero() {
			t.Errorf("%s is read while it is off", client)
		}
	}
}
