package index

import (
	"fmt"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// weekFixture is a Tuesday noon, with usage at hours since the Monday of the
// week before.
func weekFixture(t *testing.T) (*Store, time.Time) {
	t.Helper()
	monday := time.Date(2026, 1, 5, 0, 0, 0, 0, time.Local)
	at := func(hours float64) time.Time {
		return monday.AddDate(0, 0, -7).Add(time.Duration(hours * float64(time.Hour)))
	}
	price := meter.Price{Model: "priced", From: instant.AddDate(-1, 0, 0), Until: instant.AddDate(1, 0, 0), Input: 1e6, Output: 1e6}
	var events []meter.Event
	use := func(hours float64, client, model string, tokens int64) {
		e := event(fmt.Sprint("e", len(events)), tokens, 0)
		e.Client, e.Connection, e.Model, e.At = client, "openai", model, at(hours)
		switch client {
		case "claude":
			e.Connection = "default"
		case "opencode":
			e.Connection = "somewhere"
		}
		events = append(events, e)
	}
	const week = 7 * 24
	use(10, "codex", "priced", 4000)      // Monday
	use(36.1, "claude", "priced", 90_000) // Tuesday, just after the time of the comparison
	use(100, "claude", "other", 5000)     // the rest of that week
	use(week+10, "codex", "priced", 1000)
	use(week+11, "claude", "priced", 7000)
	use(week+12, "opencode", "secret", 300)
	var windows []meter.Sample
	read := func(hours, used float64) {
		windows = append(windows, meter.Sample{Origin: []string{"codex_log", "codex_rpc"}[len(windows)%2], Client: "codex", Subscription: "chatgpt", Account: "one", Pool: "codex", Minutes: weekMinutes, AsOf: at(hours), Used: &used})
	}
	read(20, 31)
	read(30, 64)
	read(60, 98) // after the time of the comparison
	read(week+5, 12)
	read(week+6, 9)
	refuse := func(hours float64, session, period string) meter.LimitRejection {
		return meter.LimitRejection{Client: "claude", Session: session, Period: period, AsOf: at(hours), Reset: at(hours).Truncate(24 * time.Hour).Add(48 * time.Hour)}
	}
	refusals := []meter.LimitRejection{
		refuse(9, "a", "five_hour"), refuse(9.1, "b", "five_hour"), refuse(9.1, "b", "seven_day"), refuse(80, "a", "five_hour"),
		refuse(week+9, "a", "five_hour"),
	}
	db := database(t)
	if err := db.commit(t.Context(), []change{{key: "fixture", events: events, windows: windows, state: stream{Client: "claude", Rejections: refusals}}}, Status{}, meter.Preferences{Prices: []meter.Price{price}}, true); err != nil {
		t.Fatal(err)
	}
	return db, monday
}

func wantChange(t *testing.T, what string, got Change, before, now float64) {
	t.Helper()
	checkAmount(t, what+" before", got.Before, before)
	checkAmount(t, what+" now", got.Now, now)
}

func TestWeeklyComparesTheSameHours(t *testing.T) {
	db, monday := weekFixture(t)
	until := monday.Add(36 * time.Hour)
	r, err := db.Query(t.Context(), Request{Command: "report", Now: until, From: &monday, Until: &until})
	if err != nil {
		t.Fatal(err)
	}
	w := r.Weekly
	if len(w.Models) != 2 || w.Models[0].Model != "priced" || w.Models[1].Model != "secret" {
		t.Fatalf("%+v", w.Models)
	}
	wantChange(t, "priced", w.Models[0].Tokens, 4000, 8000)
	wantChange(t, "secret", w.Models[1].Tokens, 0, 300)
	if len(w.Subscriptions) != 3 || w.Subscriptions[0].Subscription != "claude" || w.Subscriptions[1].Subscription != "chatgpt" {
		t.Fatalf("%+v", w.Subscriptions)
	}
	wantChange(t, "claude", w.Subscriptions[0].USD, 0, 7)
	wantChange(t, "chatgpt", w.Subscriptions[1].USD, 4, 1)
	if s := w.Subscriptions[2]; s.Subscription != "unknown" || s.USD.Now != nil || *s.USD.Before != 0 || !s.Partial || !s.PartialNow || s.PartialBefore {
		t.Errorf("usage without a price has no amount: %+v", s)
	}
	wantChange(t, "quota", w.Quota, 64, 12)
	wantChange(t, "quota of chatgpt", w.Subscriptions[1].Quota, 64, 12)
	if w.Subscriptions[0].Quota != (Change{}) || w.Speed != (Change{}) {
		t.Errorf("no reading is not zero: %+v", w)
	}
	wantChange(t, "refusals", w.Refusals, 2, 1)
	if r.Rejections != nil {
		t.Error("the single refusals belong to discover")
	}
}

func TestWeeklyDaysCoverBothWeeks(t *testing.T) {
	db, monday := weekFixture(t)
	until := monday.Add(36 * time.Hour)
	q := Request{Command: "report", Desktop: true, Now: until, From: &monday, Until: &until}
	r, err := db.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	days := r.Weekly.Days
	if len(days) != 4 || !days[0].Day.Equal(monday.AddDate(0, 0, -7)) || days[1].USD["claude"] != 90 || !days[3].Day.Equal(monday) || days[3].USD["chatgpt"] != 1 {
		t.Fatalf("%+v", days)
	}
	q.Subscription, q.Inferred = "chatgpt", true
	if r, err = db.Query(t.Context(), q); err != nil || len(r.Weekly.Subscriptions) != 1 || r.Weekly.Refusals != (Change{}) {
		t.Fatalf("%+v %v", r.Weekly, err)
	}
	q.Model = "priced"
	if r, err = db.Query(t.Context(), q); err != nil || r.Weekly.Quota != (Change{}) {
		t.Fatalf("one model stands for the quota: %+v %v", r.Weekly, err)
	}
}
