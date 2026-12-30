package adapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

const private = "/Users/me/folder me@example.com"

var (
	at     = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	forApp = UsageRequest{Client: "ext.acme.app", Profile: "work"}
)

func usageOf(e ...meter.Event) UsageResult {
	return UsageResult{Mode: ModeIncremental, Complete: true, Events: e}
}

func anEvent() meter.Event {
	return meter.Event{ID: "req-1", At: at, Session: private, Project: private, Account: private, Creator: private, Model: "m", Connection: "team", Input: 10, Output: 2, Total: 12, Cached: 4}
}

func TestNothingOfAPersonGetsThrough(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	r := usageOf(anEvent())
	r.Rejections = []meter.LimitRejection{{Session: private, Account: private, Period: private, AsOf: at}}
	got, err := s.Usage(forApp, r)
	if err != nil {
		t.Fatal(err)
	}
	found, err := s.Discovery(DiscoveryResult{
		Profiles:    []ProfileDiscovery{{Client: "ext.acme.app", Profile: private, Name: private}, {Client: "ext.acme.app", Profile: private}},
		Connections: []ConnectionDiscovery{{Client: "opencode", Profile: private, Connection: private, Provider: private, Model: private}},
		Hints:       []SubscriptionHint{{Client: "opencode", Subscription: "ext.acme.pro", Account: private, Connection: private, Profile: private}},
		Offers:      []QuotaOffer{{Client: "ext.acme.app", Subscription: "ext.acme.pro", Profile: private, Account: private}, {Client: "ext.acme.app", Subscription: "ext.acme.pro"}},
	})
	if err != nil || len(found.Profiles) != 1 || found.Offers[1].Account != s.unnamed("ext.acme.app", "default") {
		t.Fatalf("%+v %v", found, err)
	}
	for _, v := range []any{got, found} {
		data, err := json.Marshal(v)
		if err != nil || strings.Contains(string(data), "me@example.com") || strings.Contains(string(data), "/Users") {
			t.Fatal(string(data), err)
		}
	}
	e := got.Events[0]
	if e.ID != "ext:acme:app:work:req-1" || e.Client != "ext.acme.app" || e.Profile != "work" || e.Session == e.Project || e.Account != found.Offers[0].Account {
		t.Fatalf("%+v", e)
	}
	// The same text has another digest for another adapter.
	other := acmeManifest()
	other.ID = "other"
	theirs, err := NewSanitizer(other).Usage(UsageRequest{Client: "ext.other.app", Profile: "work"}, usageOf(anEvent()))
	if err != nil || theirs.Events[0].Session == e.Session || theirs.Events[0].ID == e.ID {
		t.Fatal("two adapters share a name", err)
	}
}

func TestAnAdapterSpeaksOnlyForItself(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	for name, change := range map[string]func(*meter.Event){
		"a built-in client":       func(e *meter.Event) { e.Client = "claude" },
		"another adapter":         func(e *meter.Event) { e.Client = "ext.other.app" },
		"another of its clients":  func(e *meter.Event) { e.Client = "ext.acme.codex" },
		"another profile":         func(e *meter.Event) { e.Profile = "home" },
		"no ID":                   func(e *meter.Event) { e.ID = "" },
		"no time":                 func(e *meter.Event) { e.At = time.Time{} },
		"a year nobody can write": func(e *meter.Event) { e.At = at.AddDate(9000, 0, 0) },
		"negative output":         func(e *meter.Event) { e.Output, e.Total = -2, 8 },
		"another sum":             func(e *meter.Event) { e.Total = 13 },
		"more cache than input":   func(e *meter.Event) { e.Cached = 11 },
		"more hours than writes":  func(e *meter.Event) { e.WriteHour = 1 },
		"absurd figures":          func(e *meter.Event) { e.Input, e.Total = maxTokens, maxTokens+2 },
		"activity with tokens":    func(e *meter.Event) { e.NoUsage = true },
		"a negative cost":         func(e *meter.Event) { less := -1.0; e.ReportedUSD = &less },
		"a negative time":         func(e *meter.Event) { e.OutputMS = -1 },
	} {
		e := anEvent()
		change(&e)
		if got, err := s.Usage(forApp, usageOf(anEvent(), e)); !errors.Is(err, ErrResult) || len(got.Events) != 0 {
			t.Errorf("%s is accepted: %v", name, err)
		}
	}
	for _, client := range []string{"claude", "opencode", "ext.other.app", "ext.acme.nobody"} {
		if _, err := s.Usage(UsageRequest{Client: client, Profile: "work"}, usageOf()); err == nil {
			t.Error("usage of", client)
		}
	}
	// What ties a request to those of others is dropped, whoever wrote it.
	e := anEvent()
	e.MirrorSession, e.MirrorIDs, e.ExtraProfile, e.AccountConflict, e.Basis, e.Turn = "s", []string{"x"}, true, true, "response", "t"
	got, err := s.Usage(forApp, usageOf(e))
	if err != nil || !unlinked(got.Events[0]) || got.Events[0].Turn != "" {
		t.Fatalf("%+v %v", got, err)
	}
}

func aReading(change func(*meter.Observation)) meter.Observation {
	left := 3.5
	o := meter.Observation{Kind: meter.ObservationBalance, Subscription: "ext.acme.pro", Pool: "main", AsOf: at, Currency: "USD", Remaining: &left}
	change(&o)
	return o
}

// A reading without an adapter would pass for one of Tokenbit's own.
func TestAReadingCannotPassForAnother(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	take := func(o meter.Observation) (UsageResult, error) {
		r := usageOf()
		r.Observations = []meter.Observation{o}
		return s.Usage(forApp, r)
	}
	for _, claimed := range []string{"", "other", "acme"} {
		got, err := take(aReading(func(o *meter.Observation) { o.Adapter, o.Origin, o.Account = claimed, "codex_rpc", private }))
		if err != nil || got.Observations[0].Adapter != "acme" || got.Observations[0].Origin != originUsage || !digest.MatchString(got.Observations[0].Account) {
			t.Fatalf("%q: %+v %v", claimed, got, err)
		}
	}
	for name, change := range map[string]func(*meter.Observation){
		"a built-in subscription":       func(o *meter.Observation) { o.Subscription = "claude" },
		"one that nobody described":     func(o *meter.Observation) { o.Subscription = "ext.acme.gold" },
		"one of another adapter":        func(o *meter.Observation) { o.Subscription = "ext.other.pro" },
		"the client of another":         func(o *meter.Observation) { o.Client = "codex" },
		"a built-in client it enriches": func(o *meter.Observation) { o.Client = "opencode" },
		"nothing that remains":          func(o *meter.Observation) { o.Remaining = nil },
	} {
		if _, err := take(aReading(change)); !errors.Is(err, ErrResult) {
			t.Errorf("%s is accepted: %v", name, err)
		}
	}
}

func TestDiscoveryNamesOnlyWhatIsItsOwn(t *testing.T) {
	t.Setenv("HOME", filepath.Dir(t.TempDir()))
	t.Setenv("USERPROFILE", filepath.Dir(t.TempDir()))
	s := NewSanitizer(acmeManifest())
	for name, r := range map[string]DiscoveryResult{
		"a profile of a built-in client":   {Profiles: []ProfileDiscovery{{Client: "opencode", Profile: "p"}}},
		"a client it did not describe":     {Connections: []ConnectionDiscovery{{Client: "ext.acme.x", Connection: "c"}}},
		"a built-in client it never named": {Connections: []ConnectionDiscovery{{Client: "claude", Connection: "c"}}},
		"a built-in subscription":          {Hints: []SubscriptionHint{{Client: "ext.acme.app", Subscription: "claude"}}},
		"an offer for another":             {Offers: []QuotaOffer{{Client: "ext.acme.app", Subscription: "ext.other.pro", Profile: "p"}}},
		"a file outside of its scopes":     {WatchPaths: []string{filepath.Join(t.TempDir(), "x")}},
		"a relative file":                  {WatchPaths: []string{".acme/log"}},
		"more than anybody has":            {Profiles: make([]ProfileDiscovery, MaxDiscovered+1)},
	} {
		if _, err := s.Discovery(r); !errors.Is(err, ErrResult) {
			t.Errorf("%s is accepted: %v", name, err)
		}
	}
	inside := filepath.Join(s.scopes[0], "log")
	if got, err := s.Discovery(DiscoveryResult{WatchPaths: []string{inside}}); err != nil || !slices.Equal(got.WatchPaths, []string{inside}) {
		t.Fatal(got, err)
	}
}

func TestUsageGoesOnWhereItStopped(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	page := func(id string) UsageResult {
		return UsageResult{Mode: ModeSnapshot, SnapshotID: id, NextCursor: Cursor{Offset: 1}}
	}
	next := forApp
	next.SnapshotID = "a"
	if _, err := s.Usage(next, page("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Usage(next, page("b")); !errors.Is(err, ErrSnapshot) {
		t.Fatal("another snapshot goes on with this one:", err)
	}
	if _, err := s.Usage(next, usageOf()); !errors.Is(err, ErrSnapshot) {
		t.Fatal("a snapshot turns into something else:", err)
	}
	for _, token := range []string{"/Users/me/log", "me@example.com", `C:\log`, "a b"} {
		if _, err := s.Usage(forApp, UsageResult{Mode: ModeIncremental, NextCursor: Cursor{Token: token}}); !errors.Is(err, ErrCursor) {
			t.Errorf("the index would keep %q: %v", token, err)
		}
	}
	one := acmeManifest()
	one.UsageModes = []string{ModeSnapshot}
	if _, err := NewSanitizer(one).Usage(forApp, usageOf()); !errors.Is(err, ErrResult) {
		t.Fatal("a mode that the manifest does not have:", err)
	}
}

func TestAQuotaIsTheOneThatWasAskedFor(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	offer := QuotaOffer{Subscription: "ext.acme.pro", Client: "opencode", Profile: "p", Account: s.account("one")}
	ask := func(change func(*meter.Observation)) (QuotaResult, error) {
		return s.Quota(QuotaRequest{offer}, QuotaResult{Subject: private, Observations: []meter.Observation{aReading(change)}})
	}
	got, err := ask(func(o *meter.Observation) { o.Account = "one" })
	if err != nil || got.Observations[0].Client != "opencode" || got.Observations[0].Account != offer.Account || !digest.MatchString(got.Subject) {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err = ask(func(o *meter.Observation) { o.Account = "two" }); !errors.Is(err, ErrResult) {
		t.Fatal("another login answered:", err)
	}
	if _, err = ask(func(o *meter.Observation) { o.Subscription = "ext.acme.free" }); !errors.Is(err, ErrResult) {
		t.Fatal("another plan answered:", err)
	}
}

// Many tools count their requests from one, in each profile.
func TestAnIDCountsWithinItsProfileAlone(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	seen := map[string]bool{}
	for _, raw := range []string{"1", "req/1"} { // kept as it is, and as a digest
		for _, client := range []string{"ext.acme.app", "ext.acme.codex"} {
			for _, profile := range []string{"home", "work"} {
				e := anEvent()
				e.ID = raw
				got, err := s.Usage(UsageRequest{Client: client, Profile: profile}, usageOf(e))
				if err != nil || seen[got.Events[0].ID] {
					t.Fatal(client, profile, got.Events, err)
				}
				seen[got.Events[0].ID] = true
			}
		}
	}
	// What is read and what is handed over are the same request.
	reg := RegisteredAdapter{ID: "acme", Manifest: acmeManifest()}
	handed, err := DecodeIngest(reg, []byte(`{"type":"usage","id":"1","client":"codex","profile":"home","at":"2026-01-02T03:04:05Z"}`+"\n"+usageEnd))
	if err != nil || !seen[handed[0].Result.Events[0].ID] {
		t.Fatalf("%+v %v", handed, err)
	}
}

// The latest reading counts, so that one from next year would count until then.
// What came with it has done nothing wrong.
func TestAReadingFromTheFutureIsLeftOutAlone(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	s.now = func() time.Time { return at }
	reading := func(ahead time.Duration, pool string) meter.Observation {
		return aReading(func(o *meter.Observation) { o.AsOf, o.Pool = at.Add(ahead), pool })
	}
	r := usageOf(anEvent())
	r.Gaps = map[string]int{"odd": 2, gapFuture: 1}
	r.Observations = []meter.Observation{reading(-time.Hour, "a"), reading(11*time.Minute, "b"), reading(9*time.Minute, "c"), reading(9000*time.Hour, "d")}
	got, err := s.Usage(forApp, r)
	if err != nil || len(got.Events) != 1 || len(got.Observations) != 2 || got.Observations[1].Pool != "c" {
		t.Fatalf("%+v %v", got, err)
	}
	if !maps.Equal(got.Gaps, map[string]int{"odd": 2, gapFuture: 3}) || len(r.Observations) != 4 || r.Gaps[gapFuture] != 1 {
		t.Fatal(got.Gaps, r.Gaps)
	}
	// One that is wrong in another way is no matter of the clock.
	r.Observations = []meter.Observation{aReading(func(o *meter.Observation) { o.AsOf, o.Subscription = at.Add(time.Hour), "claude" })}
	if _, err := s.Usage(forApp, r); !errors.Is(err, ErrResult) {
		t.Fatal(err)
	}
	// As many reasons as there can be still leave room for this one.
	r.Observations, r.Gaps = []meter.Observation{reading(time.Hour, "a")}, map[string]int{}
	for i := range MaxResultGaps - 1 {
		r.Gaps[fmt.Sprint("reason", i)] = MaxGapCount
	}
	if got, err := s.Usage(forApp, r); err != nil || len(got.Gaps) != MaxResultGaps || got.Validate() != nil {
		t.Fatal(len(got.Gaps), err)
	}
	// Somebody who asks for a quota gets it, or is told that there is none.
	offer := QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "work", Account: s.unnamed("ext.acme.app", "work")}
	if _, err := s.Quota(QuotaRequest{offer}, QuotaResult{Observations: []meter.Observation{reading(time.Hour, "a")}}); !errors.Is(err, ErrResult) {
		t.Fatal(err)
	}
}

func TestASessionCountsWithinItsProfileAlone(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	seen := map[string]string{}
	for _, raw := range []string{"1", ""} {
		for _, client := range []string{"ext.acme.app", "ext.acme.codex"} {
			for _, profile := range []string{"home", "work"} {
				e := anEvent()
				e.Session = raw
				r := usageOf(e)
				r.Rejections = []meter.LimitRejection{{Session: raw, AsOf: at}}
				got, err := s.Usage(UsageRequest{Client: client, Profile: profile}, r)
				if err != nil {
					t.Fatal(err)
				}
				session, refused := got.Events[0].Session, got.Rejections[0].Session
				if where := client + profile + raw; seen[session] != "" || !digest.MatchString(session) {
					t.Fatalf("%s has the session of %s", where, seen[session])
				} else {
					seen[session] = where
				}
				if raw != "" && refused != session || raw == "" && refused != "" {
					t.Fatal("a refusal belongs to another session than its request", refused, session)
				}
			}
		}
	}
}

// Nobody knows who is signed in where no account is named. Two profiles can be
// two people, and the same profile is always the same one.
func TestAnAccountWithoutANameStaysInItsProfile(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	seen := map[string]string{}
	for _, client := range []string{"ext.acme.app", "ext.acme.codex", "opencode"} {
		for _, profile := range []string{"home", "work", private, ""} {
			where := client + "|" + profile
			found, err := s.Discovery(DiscoveryResult{Offers: []QuotaOffer{{Client: client, Subscription: "ext.acme.pro", Profile: profile}}})
			if err != nil {
				t.Fatal(where, err)
			}
			offer := found.Offers[0]
			if seen[offer.Account] != "" || !digest.MatchString(offer.Account) || offer.Account == s.account("") {
				t.Fatalf("%s has the account of %s: %q", where, seen[offer.Account], offer.Account)
			}
			seen[offer.Account] = where
			// What it reads there, by itself or because the owner asked, is of the same account.
			o := aReading(func(o *meter.Observation) { o.Client, o.Profile, o.Account = client, profile, "" })
			asked, err := s.Quota(QuotaRequest{offer}, QuotaResult{Observations: []meter.Observation{o}})
			if err != nil || asked.Observations[0].Account != offer.Account {
				t.Fatal(where, asked.Observations, err)
			}
			if client == "opencode" {
				continue // whose usage Tokenbit reads by itself
			}
			usage := UsageResult{Mode: ModeIncremental, Complete: true, Observations: []meter.Observation{o}}
			got, err := s.Usage(UsageRequest{Client: client, Profile: offer.Profile}, usage)
			if err != nil || got.Observations[0].Account != offer.Account {
				t.Fatal(where, got.Observations, err)
			}
			if _, err := s.Verify(SourceUsage{Client: client, Profile: offer.Profile, Result: got}); err != nil {
				t.Fatal(where, "it is refused when it comes from a file:", err)
			}
		}
	}
	other := acmeManifest()
	other.ID = "other"
	if NewSanitizer(other).unnamed("opencode", "home") == s.unnamed("opencode", "home") {
		t.Fatal("two adapters have the same account")
	}
}
