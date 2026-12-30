package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// pages is an adapter that has two pages of usage and one quota.
type pages struct{}

var (
	_ Discoverer  = pages{}
	_ UsageReader = pages{}
	_ QuotaReader = pages{}
)

func (pages) Descriptor() meter.Catalog {
	return meter.Catalog{Clients: []meter.ClientDescriptor{{ID: "ext.acme.app", Adapter: "acme"}}}
}

func (pages) Discover(context.Context) (DiscoveryResult, error) {
	return DiscoveryResult{Profiles: []ProfileDiscovery{{Client: "ext.acme.app", Profile: "p"}}}, nil
}

func (pages) ReadUsage(_ context.Context, req UsageRequest) (UsageResult, error) {
	if err := req.Cursor.Validate(); err != nil {
		return UsageResult{}, err
	}
	next := Cursor{Offset: req.Cursor.Offset + 1, Token: "page"}
	return UsageResult{Mode: ModeIncremental, NextCursor: next, Complete: next.Offset == 2}, nil
}

func (pages) ReadQuota(_ context.Context, req QuotaRequest) (QuotaResult, error) {
	left := 3.5
	return QuotaResult{Observations: []meter.Observation{{
		Kind: meter.ObservationBalance, Adapter: "acme", Client: req.Client, Subscription: req.Subscription, Account: req.Account,
		Pool: "main", AsOf: time.Unix(1, 0), Currency: "USD", Remaining: &left,
	}}}, nil
}

func TestAnAdapterIsReadToItsEnd(t *testing.T) {
	var at Cursor
	for turn := 1; ; turn++ {
		r, err := pages{}.ReadUsage(t.Context(), UsageRequest{Client: "ext.acme.app", Profile: "p", Cursor: at})
		if err != nil || turn > 2 {
			t.Fatal(turn, err)
		}
		// The place goes through the index as text.
		data, err := json.Marshal(r.NextCursor)
		if err != nil || json.Unmarshal(data, &at) != nil || at != r.NextCursor {
			t.Fatal(string(data), at, err)
		}
		if r.Complete {
			break
		}
	}
	q, err := pages{}.ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}})
	if err != nil || len(q.Observations) != 1 || !q.Observations[0].Valid() {
		t.Fatal(q, err)
	}
}

func TestCursorIsBounded(t *testing.T) {
	for name, c := range map[string]struct {
		at Cursor
		ok bool
	}{
		"the beginning":       {Cursor{}, true},
		"every field":         {Cursor{Offset: 9, Stamp: time.Unix(1, 0), Token: "é" + strings.Repeat("x", MaxCursorToken-2)}, true},
		"before the start":    {Cursor{Offset: -1}, false},
		"a long token":        {Cursor{Token: strings.Repeat("x", MaxCursorToken+1)}, false},
		"a token of lines":    {Cursor{Token: "a\nb"}, false},
		"a token of bytes":    {Cursor{Token: "\xff"}, false},
		"a clock running off": {Cursor{Stamp: time.Unix(1, 0).AddDate(10000, 0, 0)}, false},
	} {
		if err := c.at.Validate(); (err == nil) != c.ok || err != nil && !errors.Is(err, ErrCursor) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if data, err := json.Marshal(UsageRequest{Client: "ext.acme.app", Profile: "p"}); err != nil || string(data) != `{"client":"ext.acme.app","profile":"p"}` {
		t.Error(string(data), err)
	}
}

// Each result has everything it may have, so that a single change spoils it.
func fullDiscovery() DiscoveryResult {
	return DiscoveryResult{
		Profiles:    []ProfileDiscovery{{Client: "ext.acme.app", Profile: "p", Name: "Work"}},
		Connections: []ConnectionDiscovery{{Client: "opencode", Profile: "p", Connection: "acme", Provider: "acme", Model: "maker/model-1:free"}},
		Hints:       []SubscriptionHint{{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Connection: "default", Account: "me", Last: time.Unix(1, 0)}},
		Offers:      []QuotaOffer{{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}},
	}
}

func fullUsage(t *testing.T) UsageResult {
	return UsageResult{
		Mode: ModeSnapshot, SnapshotID: "s-1", Events: make([]meter.Event, MaxResultEvents), Gaps: map[string]int{"missing_usage": 3}, NextCursor: Cursor{Offset: 9},
		Rejections:   []meter.LimitRejection{{Client: "ext.acme.app", Origin: "acme_log", Period: "five_hour", AsOf: time.Unix(1, 0), Reset: time.Unix(9, 0)}},
		Observations: fullQuota(t).Observations,
	}
}

func fullQuota(t *testing.T) QuotaResult {
	t.Helper()
	q, err := pages{}.ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}})
	if err != nil {
		t.Fatal(err)
	}
	q.Subject, q.Code, q.RetryAfter = "fingerprint", "rate_limited", time.Minute
	return q
}

func TestResultsAreChecked(t *testing.T) {
	far := time.Unix(1, 0).AddDate(10000, 0, 0)
	check := func(name string, err error, ok bool) {
		t.Helper()
		if (err == nil) != ok || err != nil && !errors.Is(err, ErrResult) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: it repeats what the adapter wrote: %v", name, err)
		}
	}
	check("an empty discovery", DiscoveryResult{}.Validate(), true)
	check("a discovery", fullDiscovery().Validate(), true)
	for name, spoil := range map[string]func(*DiscoveryResult){
		"an unknown client":         func(r *DiscoveryResult) { r.Profiles[0].Client = "secret" },
		"no profile":                func(r *DiscoveryResult) { r.Profiles[0].Profile = "" },
		"a path for a name":         func(r *DiscoveryResult) { r.Profiles[0].Name = "/home/secret" },
		"a name turned around":      func(r *DiscoveryResult) { r.Profiles[0].Name = "\u202ekroW" },
		"no connection":             func(r *DiscoveryResult) { r.Connections[0].Connection = "" },
		"a model of several words":  func(r *DiscoveryResult) { r.Connections[0].Model = "a secret model" },
		"a sign of nothing":         func(r *DiscoveryResult) { r.Hints[0].Subscription = "" },
		"an address for an account": func(r *DiscoveryResult) { r.Hints[0].Account = "secret@example.com" },
		"a sign that ran wild":      func(r *DiscoveryResult) { r.Hints[0].Last = far },
		"an offer without account":  func(r *DiscoveryResult) { r.Offers[0].Account = "" },
		"an offer without profile":  func(r *DiscoveryResult) { r.Offers[0].Profile = "" },
		"too many profiles":         func(r *DiscoveryResult) { r.Profiles = slices.Repeat(r.Profiles, MaxDiscovered+1) },
		"too many connections":      func(r *DiscoveryResult) { r.Connections = slices.Repeat(r.Connections, MaxDiscovered+1) },
		"too many signs":            func(r *DiscoveryResult) { r.Hints = slices.Repeat(r.Hints, MaxDiscovered+1) },
		"too many offers":           func(r *DiscoveryResult) { r.Offers = slices.Repeat(r.Offers, MaxDiscovered+1) },
	} {
		r := fullDiscovery()
		spoil(&r)
		check(name, r.Validate(), false)
	}

	check("usage", fullUsage(t).Validate(), true)
	for _, mode := range []string{ModeIncremental, ModeSnapshot} {
		check("nothing new, "+mode, UsageResult{Mode: mode, Complete: true}.Validate(), true)
	}
	for name, spoil := range map[string]func(*UsageResult){
		"no mode":                     func(r *UsageResult) { r.Mode, r.SnapshotID = "", "" },
		"an unknown mode":             func(r *UsageResult) { r.Mode, r.SnapshotID = "secret", "" },
		"an addition by snapshot":     func(r *UsageResult) { r.Mode = ModeIncremental },
		"a snapshot without label":    func(r *UsageResult) { r.SnapshotID = "a secret" },
		"a partial snapshot unmarked": func(r *UsageResult) { r.SnapshotID, r.Complete = "", false },
		"a gap in words":              func(r *UsageResult) { r.Gaps = map[string]int{"a secret file": 1} },
		"a gap in capitals":           func(r *UsageResult) { r.Gaps = map[string]int{"Missing": 1} },
		"a gap without reason":        func(r *UsageResult) { r.Gaps = map[string]int{"": 1} },
		"a long reason":               func(r *UsageResult) { r.Gaps = map[string]int{strings.Repeat("x", 65): 1} },
		"a gap of nothing":            func(r *UsageResult) { r.Gaps["missing_usage"] = 0 },
		"a gap below zero":            func(r *UsageResult) { r.Gaps["missing_usage"] = -1 },
		"an endless gap":              func(r *UsageResult) { r.Gaps["missing_usage"] = MaxGapCount + 1 },
		"too many reasons": func(r *UsageResult) {
			for i := range MaxResultGaps {
				r.Gaps[fmt.Sprint("reason_", i)] = 1
			}
		},
		"a place that cannot be kept": func(r *UsageResult) { r.NextCursor.Offset = -1 },
		"too many events":             func(r *UsageResult) { r.Events = make([]meter.Event, MaxResultEvents+1) },
		"too many observations":       func(r *UsageResult) { r.Observations = slices.Repeat(r.Observations, MaxResultObservations+1) },
		"a reading of Claude":         func(r *UsageResult) { r.Observations[0].Subscription = "claude" },
		"too many rejections":         func(r *UsageResult) { r.Rejections = slices.Repeat(r.Rejections, MaxResultRejections+1) },
		"a rejection by nobody":       func(r *UsageResult) { r.Rejections[0].Client = "" },
		"a rejection at no time":      func(r *UsageResult) { r.Rejections[0].AsOf = time.Time{} },
		"a rejection that ran wild":   func(r *UsageResult) { r.Rejections[0].Reset = far },
	} {
		r := fullUsage(t)
		spoil(&r)
		check(name, r.Validate(), false)
	}
	if err := (UsageResult{Mode: ModeSnapshot, SnapshotID: "s-1", NextCursor: Cursor{Offset: -1}}).Validate(); !errors.Is(err, ErrCursor) {
		t.Error("a bad place is not named:", err)
	}

	check("a quota", fullQuota(t).Validate(), true)
	for name, spoil := range map[string]func(*QuotaResult){
		"a subject of words":        func(r *QuotaResult) { r.Subject = "a secret" },
		"a status of words":         func(r *QuotaResult) { r.Code = "a secret went wrong" },
		"a wait below zero":         func(r *QuotaResult) { r.RetryAfter = -1 },
		"a wait of years":           func(r *QuotaResult) { r.RetryAfter = MaxRetryAfter + 1 },
		"a reading without account": func(r *QuotaResult) { r.Observations[0].Account = "" },
		"too many readings":         func(r *QuotaResult) { r.Observations = slices.Repeat(r.Observations, MaxResultObservations+1) },
	} {
		r := fullQuota(t)
		spoil(&r)
		check(name, r.Validate(), false)
	}
	if data, err := json.Marshal(UsageResult{Mode: ModeSnapshot, SnapshotID: "s-1", Complete: true}); err != nil || string(data) != `{"mode":"snapshot","snapshot_id":"s-1","complete":true}` {
		t.Error(string(data), err)
	}
}
