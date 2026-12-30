package meter

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
)

func TestForecastAndReset(t *testing.T) {
	now := time.Date(2026, 1, 5, 14, 0, 0, 0, time.UTC)
	sample := func(minutes int, used float64) Sample {
		return Sample{Subscription: "plan", Account: "a", Pool: "requests", AsOf: now.Add(time.Duration(minutes) * time.Minute), Minutes: 300, Reset: now.Add(130 * time.Minute), Used: &used, Fixed: true}
	}
	a, b, c := sample(-60, 76), sample(-30, 82), sample(0, 88)
	w := Forecast([]Sample{c, b, a}, time.Time{}, now)
	if !w.Risk || w.GapSeconds != 4200 || w.Exhaust == nil || !w.Exhaust.Equal(now.Add(time.Hour)) || !w.Alert {
		t.Fatalf("%+v", w)
	}
	if Forecast([]Sample{a, c, c, c}, time.Time{}, now).Alert {
		t.Fatal("one rise was replayed")
	}
	if Forecast([]Sample{a, b, c, sample(1, 88)}, time.Time{}, now.Add(time.Minute)).Alert {
		t.Fatal("cached repeat triggered")
	}
	other := c
	other.Account = "b"
	reset := c
	reset.Reset = reset.Reset.Add(time.Minute)
	rolling := c
	rolling.Fixed = false
	for _, d := range []Sample{sample(0, 45), other, reset, rolling} {
		if n := Forecast([]Sample{a, b, d}, time.Time{}, now); n.Exhaust != nil || n.Alert {
			t.Errorf("unsafe forecast %+v", n)
		}
	}
	if !Forecast([]Sample{a, b, c}, time.Time{}, now.Add(20*time.Minute)).Stale {
		t.Fatal("stale")
	}
}
func TestCostAndRules(t *testing.T) {
	today := time.Now().UTC()
	e := Event{Client: "opencode", Connection: "a", At: today, Model: "gpt-6.2-sol", Tokens: codex.Tokens{Input: 100, Cached: 90, Output: 10, Total: 110}}
	p := Preferences{}
	check := func(sub, kind string) {
		t.Helper()
		x, y, _ := p.Bind(e)
		if x != sub || y != kind {
			t.Errorf("got %s %s", x, y)
		}
	}
	check("unknown", "unknown")
	a := Binding{Client: "opencode", Connection: "a", From: today.Add(-time.Hour), Until: today.Add(time.Hour), Subscription: "go", Kind: "included"}
	p.Bindings = []Binding{a}
	check("go", "included")
	e.At = a.Until
	check("unknown", "unknown")
	e.At = today
	a.Subscription = "other"
	p.Bindings = append(p.Bindings, a)
	check("unknown", "unknown")
	n, _ := p.Estimate(e)
	if n == nil || *n != 129000 {
		t.Fatal("cached input was charged twice")
	}
	e.NoCache = true
	if n, _ = p.Estimate(e); n != nil {
		t.Fatal("guessed missing cache")
	}
	e.NoCache = false
	e.Model = "unsupported"
	if n, _ = p.Estimate(e); n != nil {
		t.Fatal("unknown rate charged")
	}
	p.Prices = []Price{{Model: e.Model, From: today, Until: today.Add(time.Second), Input: 10, Read: 1, Output: 100}}
	if n, _ = p.Estimate(e); n == nil || *n != 1190 {
		t.Fatal("dated override not applied")
	}
	e.At = today.Add(time.Second)
	if n, _ = p.Estimate(e); n != nil {
		t.Fatal("override leaked across boundary")
	}
}
func TestInvalidPreferences(t *testing.T) {
	for _, text := range []string{
		"null",
		"{} {}",
		"{\"bindings\":[{}]}",
		"{\"unknown_field\":true}",
		"{\"disabled\":[\"fake\"]}",
		"{\"payments\":[{\"kind\":\"extra\",\"usd_cents\":-1}]}",
		`{"bindings":[{"client":"claude","connection":"anthropic","subscription":"claude","kind":"included","from":"2026-01-01T00:00:00+24:00"}]}`,
		`{"payments":[{"subscription":"claude","kind":"subscription","at":"2026-01-01T00:00:00+24:00","usd_cents":100}]}`,
		`{"windows":[{"client":"claude","subscription":"claude","account":"a","pool":"claude","as_of":"2026-01-01T00:00:00+24:00","window_minutes":300,"used_percent":10}]}`,
	} {
		if _, err := DecodePreferences([]byte(text)); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
	for _, bad := range []string{"\u3164", "\u2800", "a\u034fb", "a\ufe0fb"} {
		if ValidName(bad) {
			t.Errorf("ValidName accepted hidden %q", bad)
		}
	}
}
func TestBindingEditPreservesHistoryAndFuture(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadPreferences(dir); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	for _, i := range []int{0, 2, 1} {
		b := Binding{From: now.Add(time.Duration(i) * time.Hour), Client: "opencode", Connection: "route", Kind: "included", Subscription: []string{"first", "second", "third"}[i]}
		if err := SetBinding(dir, b); err != nil {
			t.Fatal(err)
		}
	}
	p, err := ReadPreferences(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"first", "second", "third"} {
		sub, _, _ := p.Bind(Event{At: now.Add(time.Duration(i) * time.Hour), Client: "opencode", Connection: "route"})
		if sub != want {
			t.Fatalf("binding %d: %s", i, sub)
		}
	}
}
func TestForecastFollowsAPaceThatLasts(t *testing.T) {
	const week, hours5 = 10080, 300
	now := time.Date(2026, 2, 4, 10, 0, 0, 0, time.UTC)
	type reading struct {
		ago  time.Duration
		used float64
	}
	for _, tc := range []struct {
		name     string
		minutes  int64
		age      time.Duration
		since    time.Duration // how long ago a reset emptied the window
		readings []reading
		left     time.Duration // until the end, zero without a risk
		known    bool
	}{
		{"a burst of two points in a calm week", week, 72 * time.Hour, 0, []reading{{24 * time.Hour, 30}, {2 * time.Minute, 40}, {0, 42}}, 0, true},
		{"a week used up at one pace", week, 72 * time.Hour, 0, []reading{{24 * time.Hour, 40}, {time.Hour, 60}, {0, 60}}, 48 * time.Hour, true},
		{"a day without work", week, 72 * time.Hour, 0, []reading{{24 * time.Hour, 60}, {0, 60}}, 0, true},
		{"a burst at the end of a calm window", hours5, 4 * time.Hour, 0, []reading{{time.Hour, 5}, {0, 50}}, 0, true},
		{"a window that is too young", hours5, 10 * time.Minute, 0, []reading{{5 * time.Minute, 10}, {0, 30}}, 0, false},
		{"one reading", hours5, time.Hour, 0, []reading{{0, 50}}, 0, false},
		{"the pace since a reset", hours5, 4 * time.Hour, time.Hour, []reading{{2 * time.Hour, 90}, {30 * time.Minute, 30}, {0, 80}}, 15 * time.Minute, true},
	} {
		var samples []Sample
		for _, r := range tc.readings {
			samples = append(samples, Sample{
				Subscription: "plan", Account: "a", Pool: "p", Minutes: tc.minutes, Fixed: true, Used: &r.used,
				AsOf: now.Add(-r.ago), Reset: now.Add(time.Duration(tc.minutes)*time.Minute - tc.age),
			})
		}
		var since time.Time
		if tc.since > 0 {
			since = now.Add(-tc.since)
		}
		w := Forecast(samples, since, now)
		if known := w.Reason != "insufficient_samples"; known != tc.known || w.Risk != (tc.left > 0) {
			t.Errorf("%s: %+v", tc.name, w)
		} else if w.Risk && !w.Exhaust.Equal(now.Add(tc.left)) {
			t.Errorf("%s: ends %v", tc.name, w.Exhaust)
		}
	}
}

func TestForecastEmptyAndDoesNotMutateInput(t *testing.T) {
	now := time.Date(2026, 2, 1, 10, 15, 0, 0, time.UTC)
	if w := Forecast(nil, time.Time{}, now); !w.Stale || w.Reason != "insufficient_samples" || w.Risk || w.Alert {
		t.Fatalf("empty forecast = %+v", w)
	}
	u1, u2 := 10.0, 20.0
	input := []Sample{
		{Subscription: "plan", Account: "acct", Pool: "p", Minutes: 300, AsOf: now.Add(-2 * time.Minute), Reset: now.Add(time.Hour), Used: &u1, Fixed: true},
		{Subscription: "plan", Account: "acct", Pool: "p", Minutes: 300, AsOf: now, Reset: now.Add(time.Hour), Used: &u2, Fixed: true},
	}
	w := Forecast(input, time.Time{}, now)
	if w.Stale || w.Used == nil || *w.Used != 20 {
		t.Fatalf("unexpected forecast %+v", w)
	}
	if !input[0].AsOf.Before(input[1].AsOf) {
		t.Fatal("Forecast mutated caller sample order")
	}
}
