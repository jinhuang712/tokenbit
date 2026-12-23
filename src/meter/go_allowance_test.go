package meter

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"
)

func TestGoAllowance(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		plan, model, limiting string
		used                  [3]float64
		limits, remaining     [3]float64
		available             float64
	}{
		{"go", "deepseek-v4.1-flash", "5h", [3]float64{21, 34, 12}, [3]float64{20, 50, 100}, [3]float64{15.8, 33, 88}, 15.8},
		{"go-plus", "glm-5.3", "weekly", [3]float64{25, 80, 1}, [3]float64{80, 200, 400}, [3]float64{60, 40, 396}, 40},
		{"go", "kimi-k3", "monthly", [3]float64{0, 10, 95}, [3]float64{3, 7.5, 15}, [3]float64{3, 6.75, .75}, .75},
		{"go-plus", "deepseek-v4.1-flash-fast", "5h", [3]float64{100, 0, 0}, [3]float64{16, 40, 80}, [3]float64{0, 40, 80}, 0},
	} {
		t.Run(tc.plan+"/"+tc.model, func(t *testing.T) {
			windows := goAllowanceWindows(now, tc.used)
			// Availability does not depend on input order. An unused rolling
			// window may have a moving reset and still reports its full cap.
			if tc.used[0] == 0 {
				windows[0].Fixed = false
				windows[0].Reason = "unverified_scope"
			}
			slices.Reverse(windows)
			a := GoAllowanceAt(tc.plan, tc.model, windows, now)
			if a == nil || a.Plan != tc.plan || a.Model != tc.model || a.MonthlyUSD != tc.limits[2] || a.LimitingWindow != tc.limiting || a.Reason != "" {
				t.Fatalf("unexpected allowance %+v", a)
			}
			if a.AsOf != "2026-12-22" || a.Source != "https://opencode.ai/inference/go/v1/models" || a.Caveat == "" {
				t.Fatalf("missing snapshot provenance or caveat %+v", a)
			}
			assertUSD := func(got *float64, want float64) {
				t.Helper()
				if got == nil || math.Abs(*got-want) > 1e-9 {
					t.Fatalf("amount %v, want %g", got, want)
				}
			}
			assertUSD(a.AvailableUSD, tc.available)
			for i, period := range []string{"5h", "weekly", "monthly"} {
				w := a.Windows[i]
				if w.Period != period || w.LimitUSD != tc.limits[i] || !w.AsOf.Equal(now.Add(-time.Minute)) || w.Reason != "" {
					t.Fatalf("unexpected window %+v", w)
				}
				assertUSD(w.RemainingUSD, tc.remaining[i])
			}
		})
	}
}

func TestGoAllowanceUnavailable(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, reason string
		edit         func([]Window) []Window
		missing      []int
	}{
		{"no readings", "missing_window", func(w []Window) []Window { return nil }, []int{0, 1, 2}},
		{"missing", "missing_window", func(w []Window) []Window { return w[:2] }, []int{2}},
		{"stale source", "stale_window", func(w []Window) []Window { w[1].Stale = true; return w }, []int{1}},
		{"stale timestamp", "stale_window", func(w []Window) []Window { w[1].AsOf = now.Add(-WindowTTL - time.Second); return w }, []int{1}},
		{"reset", "stale_window", func(w []Window) []Window { w[2].Reset = now; return w }, []int{2}},
		{"duplicate", "ambiguous_window", func(w []Window) []Window { return append(w, w[0]) }, []int{0}},
		{"conflicting observation", "ambiguous_window", func(w []Window) []Window { w[1].Reason = "unverified_scope"; return w }, []int{1}},
		{"wrong subscription", "unverified_scope", func(w []Window) []Window { w[1].Subscription = "claude"; return w }, []int{0, 1, 2}},
		{"unknown account", "unverified_scope", func(w []Window) []Window { w[1].Account = ""; return w }, []int{0, 1, 2}},
		{"mixed accounts", "mixed_accounts", func(w []Window) []Window { w[1].Account = "another"; return w }, []int{0, 1, 2}},
		{"different pools", "unverified_scope", func(w []Window) []Window { w[1].Pool = "other"; return w }, []int{0, 1, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			windows := tc.edit(goAllowanceWindows(now, [3]float64{10, 20, 30}))
			a := GoAllowanceAt("go", "deepseek-v4.1-flash", windows, now)
			if a == nil || a.MonthlyUSD != 100 || a.AvailableUSD != nil || a.LimitingWindow != "" || a.Reason != tc.reason {
				t.Fatalf("unexpected allowance %+v", a)
			}
			for i, w := range a.Windows {
				if slices.Contains(tc.missing, i) {
					if w.Reason != tc.reason || w.RemainingUSD != nil {
						t.Fatalf("unexpected unavailable window %+v", w)
					}
				} else if w.RemainingUSD == nil || w.Reason != "" {
					t.Fatalf("unexpected available window %+v", w)
				}
			}
		})
	}
}

func TestGoAllowanceCatalog(t *testing.T) {
	for _, plan := range []string{"go", "go-plus"} {
		models := GoModels(plan)
		if len(models) == 0 || !slices.IsSorted(models) || !slices.Contains(models, "deepseek-v4.1-flash") {
			t.Fatalf("unexpected models for %q: %v", plan, models)
		}
		for _, model := range models {
			if a := GoAllowance(plan, model, nil); a == nil || a.MonthlyUSD <= 0 {
				t.Fatalf("invalid published cap for %s/%s: %+v", plan, model, a)
			}
		}
	}
	for _, plan := range []string{"", "go-teams", "opencode-go"} {
		if GoModels(plan) != nil || GoAllowance(plan, "deepseek-v4.1-flash", nil) != nil {
			t.Fatalf("unexpected support for plan %q", plan)
		}
	}
	for _, model := range []string{"", "deepseek/deepseek-v4.1-flash-1214", "iceman-contributor-free", "some-other-model"} {
		if GoAllowance("go", model, nil) != nil {
			t.Fatalf("unexpected support for model %q", model)
		}
	}
}

func TestGoAllowanceJSONZeroAndUnknown(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	windows := goAllowanceWindows(now, [3]float64{100, 0, 0})
	for _, tc := range []struct {
		windows []Window
		want    string
	}{
		{windows, "0"},
		{windows[:2], "null"},
	} {
		data, err := json.Marshal(GoAllowanceAt("go", "hy4-flash", tc.windows, now))
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if string(fields["available_usd"]) != tc.want {
			t.Fatalf("available_usd = %s, want %s", fields["available_usd"], tc.want)
		}
	}
}

func goAllowanceWindows(now time.Time, used [3]float64) []Window {
	windows := make([]Window, 0, len(used))
	for i, period := range []string{"5h", "weekly", "monthly"} {
		sample := Sample{
			Period: period, Client: "opencode", Subscription: "opencode-go", Account: "go-default", Pool: "go",
			AsOf: now.Add(-time.Minute), Reset: now.Add(time.Hour), Minutes: [...]int64{300, 10080, 44640}[i], Used: &used[i], Fixed: true,
		}
		windows = append(windows, Forecast([]Sample{sample}, time.Time{}, now))
	}
	return windows
}
