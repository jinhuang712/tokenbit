package quota

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestCodexResetInventory(t *testing.T) {
	for _, tc := range []struct {
		scenario  string
		windows   int
		code      string
		available int
		expiries  int
	}{
		{scenario: "inventory", windows: 1, available: 4, expiries: 2},
		{scenario: "inventory-only", code: "no_windows", available: 4, expiries: 2},
		{scenario: "inventory-zero", windows: 1, available: 0},
		{scenario: "inventory-count-only", windows: 1, available: 2},
		{scenario: "inventory-invalid", windows: 1, available: -1},
		{scenario: "fallback", windows: 1, available: -1},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			s := Source{Client: "codex", Profile: "profile", Account: meter.Hash("fixture-account"), Subscription: "chatgpt"}
			result := runCodex(ctx, codexFixture(t, ctx, tc.scenario), s)
			if result.Code != tc.code || len(result.Samples) != tc.windows || result.Subject != s.Account {
				t.Fatalf("unexpected RPC result %+v", result)
			}
			inventory := result.Inventory
			if tc.available < 0 {
				if inventory != nil {
					t.Fatalf("unexpected inventory %+v", inventory)
				}
				return
			}
			if inventory == nil || inventory.Available != tc.available || len(inventory.Expiries) != tc.expiries ||
				inventory.ResetType != "codexRateLimits" || !inventory.Fresh(time.Now()) {
				t.Fatalf("unexpected inventory %+v", inventory)
			}
			if len(result.Samples) != 0 && !inventory.AsOf.Equal(result.Samples[0].AsOf) {
				t.Fatal("inventory and windows have different observation times")
			}
			if tc.expiries == 2 && inventory.Expiries[1].Sub(inventory.Expiries[0]) != time.Hour {
				t.Fatal("inventory expiries were lost or misordered")
			}
			state := State{Source: s, Enabled: true}
			state.Record(time.Now().UTC(), result)
			data, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"private-later", "private-sooner", "private-undated", "fixture title", "fixture description"} {
				if bytes.Contains(data, []byte(private)) {
					t.Fatalf("private credit detail persisted in %s", data)
				}
			}
			var saved State
			if err := json.Unmarshal(data, &saved); err != nil || saved.Inventory == nil ||
				saved.Inventory.Available != tc.available || !saved.Inventory.AsOf.Equal(inventory.AsOf) {
				t.Fatalf("inventory did not survive JSON round trip: %s (%v)", data, err)
			}
		})
	}
}

func TestCodexInvalidResetInventory(t *testing.T) {
	for _, raw := range []string{
		`null`,
		`{}`,
		`{"availableCount":null}`,
		`{"availableCount":-1}`,
		`{"availableCount":"0"}`,
		`{"availableCount":0,"credits":[{"status":"available","resetType":"codexRateLimits"}]}`,
		`{"availableCount":1,"credits":[{"status":"available","resetType":"codexRateLimits","expiresAt":9223372036854775807}]}`,
	} {
		if got := codexInventory(json.RawMessage(raw), time.Now()); got != nil {
			t.Errorf("inventory was accepted for %s: %+v", raw, got)
		}
	}
}

func TestResetInventoryFreshnessAndRefresh(t *testing.T) {
	now := time.Now().UTC()
	s := Source{Client: "codex"}
	state := State{Source: s, Enabled: true}
	good := s.Sample("codex", now, now.Add(time.Hour), 300, 50)
	expiry := now.Add(time.Minute)
	inventory := &Inventory{Available: 1, AsOf: now, Expiries: []time.Time{expiry}}
	if !inventory.Fresh(now) || inventory.Fresh(now.Add(-time.Second)) || inventory.Fresh(expiry) {
		t.Fatal("inventory freshness must respect the observation and expiry")
	}
	undated := &Inventory{AsOf: now}
	if !undated.Fresh(now.Add(meter.WindowTTL)) || undated.Fresh(now.Add(meter.WindowTTL+time.Second)) {
		t.Fatal("inventory without an expiry must still age out")
	}

	for _, result := range []Result{
		{Samples: []meter.Sample{good}},
		{Code: "provider_error"},
	} {
		state.Record(now, Result{Samples: []meter.Sample{good}, Inventory: inventory})
		if !state.Inventory.Fresh(now) {
			t.Fatal("observation was not saved")
		}
		state.Record(now.Add(time.Second), result)
		if state.Inventory != nil || state.Inventory.Fresh(now) || !state.LastSuccess.Equal(now) {
			t.Fatalf("missing inventory must clear the observation without changing the recorded quota window: %+v", state)
		}
		data, err := json.Marshal(state)
		if err != nil || bytes.Contains(data, []byte("reset_inventory")) {
			t.Fatalf("unknown inventory must be omitted: %s (%v)", data, err)
		}
	}
}
