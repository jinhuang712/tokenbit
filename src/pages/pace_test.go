package pages

import (
	"math"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func TestPaceSpendsOnlyWhatRemains(t *testing.T) {
	now := time.Date(2026, 12, 29, 23, 43, 45, 0, time.Local)
	w := left("codex", "chatgpt", "b", weeklyWindowMinutes, 31)
	w.AsOf, w.Reset, w.Fixed = now.Add(-2*time.Second), time.Date(2027, 1, 5, 9, 22, 42, 0, time.Local), true
	q, ok := w.pace(now)
	delta, _ := q.difference()
	_, _, note := q.advice(w, now)
	if !ok || pacePercent(q.target) != "8.5%" || q.used != 69 || pacePercent(q.budget) != "4.8%" || delta != "比均摊进度多用 60.5 个百分点" || note != "明天 23:43 至少留 26.2%" {
		t.Fatal(q, delta, note)
	}
	// A later refill shortens the comparison window without changing the reset.
	w.Refill.At = now.Add(-time.Hour)
	w.Refill.After = 20
	q, ok = w.pace(now)
	if !ok || q.target <= 20 || q.target >= 21 || math.Abs(q.budget+q.reserve-31) > 1e-9 {
		t.Fatal(q)
	}
	w.Minutes, w.Reset, w.Refill = 300, now.Add(2*time.Hour), meter.Reset{}
	q, ok = w.pace(now)
	if !ok || q.target != 60 || q.budget != 15.5 || q.until != now.Add(time.Hour) {
		t.Fatal(q)
	}
	w.Reset = now.Add(32 * time.Minute)
	q, ok = w.pace(now)
	title, _, note := q.advice(w, now)
	if !ok || q.budget != 31 || q.reserve != 0 || title != "重置前可用" || note != "" {
		t.Fatal(q, title, note)
	}
}

func TestPaceUsesTheActualQuotaMonth(t *testing.T) {
	end := time.Date(2027, 3, 31, 12, 0, 0, 0, time.Local)
	start := time.Date(2027, 2, 28, 12, 0, 0, 0, time.Local)
	now := start.Add(end.Sub(start) / 2)
	w := left("opencode", "opencode-go", "a", 31*minutesPerDay, 70)
	w.Reset, w.Monthly, w.AsOf = end, true, now
	q, ok := w.pace(now)
	if !ok || q.target != 50 || q.until.Sub(now) != 24*time.Hour {
		t.Fatal(q)
	}
}

func TestPaceNeedsACurrentWindow(t *testing.T) {
	w := left("codex", "chatgpt", "a", 300, 90)
	w.Reset = overviewNow.Add(time.Hour)
	for what, change := range map[string]func(*Allowance){
		"unknown":     func(w *Allowance) { w.Reset = time.Time{} },
		"past":        func(w *Allowance) { w.Reset = overviewNow },
		"old":         func(w *Allowance) { w.AsOf = overviewNow.Add(-meter.WindowTTL - time.Second) },
		"stale":       func(w *Allowance) { w.Stale = true },
		"future":      func(w *Allowance) { w.AsOf = overviewNow.Add(time.Second) },
		"pending":     func(w *Allowance) { w.Remaining = nil },
		"not started": func(w *Allowance) { left := 100.; w.Remaining = &left },
	} {
		bad := w
		change(&bad)
		if _, ok := bad.pace(overviewNow); ok {
			t.Error(what)
		}
	}
}
