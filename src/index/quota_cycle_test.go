package index

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// weekUntil is a reading of a week of Claude that ends so many hours ago, or
// ahead where that is negative.
func weekUntil(account string, ago, used, end float64) meter.Sample {
	s := weekReading(account, ago, used)
	s.Reset, s.Fixed = hoursAgo(end), true
	return s
}

func askCycle(t *testing.T, db *Store, q Request, group string, back int) Report {
	t.Helper()
	q.CycleGroup, q.CycleBack, q.Now = group, back, instant
	r, err := db.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if r.Cycle == nil || r.Cycle.Group != group || r.Cycle.Back != back {
		t.Fatalf("answered with %+v", r.Cycle)
	}
	return r
}

// Each request has its own power of two, so a sum tells which ones it is of.
func cycleStore(t *testing.T) (db *Store, week, short, other string) {
	t.Helper()
	one, two := weekUntil("one", 1, 30, -48), weekUntil("two", 20, 40, -100)
	five := one
	five.Minutes, five.Reset = 300, hoursAgo(-1)
	db = accountStore(t, meter.Preferences{}, []meter.Sample{
		weekUntil("one", 300, 80, 288), weekUntil("one", 130, 90, 120), one, five,
		weekUntil("two", 60, 10, -100), two,
	}, []accountUse{
		{ago: 119.5, tokens: 1},                                 // while only the first was read
		{ago: 40, tokens: 2},                                    // while both were read: nobody's
		{ago: 40, tokens: 4, account: "one", creator: "two"},    // the request says more than its log
		{ago: 40, tokens: 8, creator: "two"},                    // of the other account
		{ago: 120.5, tokens: 16},                                // just before the cycle began
		{ago: 125, tokens: 32, account: "two"},                  // of the other, before
		{ago: 125, tokens: 64, creator: "one"},                  // of the one before
		{ago: 290, tokens: 128, creator: "one"},                 // before that one
		{ago: 40, tokens: 256, client: "codex", creator: "one"}, // the same name elsewhere
		{ago: 3, tokens: 512, creator: "one"},                   // also in the short window
	})
	return db, one.Group(), five.Group(), two.Group()
}

func TestQuotaCycleCountsItsAccount(t *testing.T) {
	db, week, short, other := cycleStore(t)
	for _, c := range []struct {
		name       string
		group      string
		back       int
		start, end float64
		previous   bool
		want       int64
	}{
		{"current week", week, 0, 120, -48, true, 1 + 4 + 512},
		{"previous week", week, 1, 288, 120, true, 16 + 64},
		{"short window", short, 0, 4, -1, false, 512},
		{"other account", other, 0, 68, -100, false, 8},
	} {
		from, until := hoursAgo(max(c.start, 0)), hoursAgo(max(c.end, 0))
		same := pick("claude", "claude:one")
		if c.group == other {
			same = pick("claude", "claude:two")
		}
		same.From, same.Until = &from, &until
		if r := overview(t, db, Request{Filter: same}); r.Totals.Total != c.want {
			t.Fatalf("%s: the page of the account has %b, want %b", c.name, r.Totals.Total, c.want)
		}
		for _, command := range cycleCommands {
			for _, desktop := range []bool{false, true} {
				// Whatever else was picked gives way to the cycle.
				old := hoursAgo(1000)
				q := Request{Command: command, Desktop: desktop, BillingPeriod: true, TodayChart: true, Subscription: "chatgpt", Account: "x", From: &old, Group: "model"}
				r := askCycle(t, db, q, c.group, c.back)
				got := *r.Cycle
				if !got.Available || got.Reason != "" || !got.Start.Equal(hoursAgo(c.start)) || !got.Reset.Equal(hoursAgo(c.end)) || got.HasPrevious != c.previous {
					t.Errorf("%s of %q: %+v", c.name, command, got)
				}
				if got.Subscription != "claude" || got.Pool != "claude" || got.Monthly || got.Account == "" || got.Minutes == 0 {
					t.Errorf("%s of %q does not say whose it is: %+v", c.name, command, got)
				}
				if !r.Filter.From.Equal(from) || !r.Filter.Until.Equal(until) || r.Filter.Subscription != "claude" || r.Filter.Account != "" || !r.Filter.Inferred {
					t.Errorf("%s of %q: %+v", c.name, command, r.Filter)
				}
				if r.Totals.Total != c.want || r.Totals.Count != powersIn(c.want) || r.MetricState != "measured" {
					t.Errorf("%s of %q, desktop %v: %b %s, want %b", c.name, command, desktop, r.Totals.Total, r.MetricState, c.want)
				}
				checkCycleRows(t, c.name, command, r)
				if desktop && command != "usage" {
					checkCycleChart(t, c.name, command, r)
				}
			}
		}
	}
}

func checkCycleRows(t *testing.T, name, command string, r Report) {
	t.Helper()
	rows := sumOf(r.Groups)
	for _, m := range r.Models {
		rows += m.Total
	}
	if rows != r.Totals.Total {
		t.Errorf("%s of %q: rows with %b, want %b", name, command, rows, r.Totals.Total)
	}
}

func checkCycleChart(t *testing.T, name, command string, r Report) {
	t.Helper()
	if charted := sumOf(r.Usage) + sumOf(r.ModelDays); charted != r.Totals.Total || len(r.Windows) != 3 {
		t.Errorf("%s of %q: a chart with %b, want %b, beside %d windows", name, command, charted, r.Totals.Total, len(r.Windows))
	}
}

// The chart of today goes back into yesterday, and that of a cycle does not.
func TestQuotaCycleChartsNoEarlierDay(t *testing.T) {
	today := Midnight(instant.Local())
	hours := instant.Sub(today).Hours()
	day := weekUntil("one", 0.5, 20, hours-24)
	day.Minutes = 24 * 60
	db := accountStore(t, meter.Preferences{}, []meter.Sample{day}, []accountUse{
		{ago: hours + 1, tokens: 1, creator: "one"}, {ago: hours / 2, tokens: 2, creator: "one"},
	})
	r := askCycle(t, db, Request{Desktop: true, TodayChart: true}, day.Group(), 0)
	if !r.Cycle.Start.Equal(today) || !r.Hourly || r.Totals.Total != 2 || sumOf(r.Usage) != 2 {
		t.Errorf("%+v: %d tokens and %d in the chart", r.Cycle, r.Totals.Total, sumOf(r.Usage))
	}
}

const second = 1. / 3600 // in hours

// cycleSpan is in hours before now.
type cycleSpan struct{ start, end float64 }

type cycleCase struct {
	name     string
	readings []meter.Sample // each from a file of its own
	resets   []meter.Reset
	current  cycleSpan // none with a reason
	reason   string
	previous *cycleSpan
}

func (c cycleCase) check(t *testing.T) {
	db := database(t)
	changes := []change{{key: "log", events: []meter.Event{event("a", 7, 0)}}}
	for i, s := range c.readings {
		changes = append(changes, change{key: fmt.Sprint("reading", i), windows: []meter.Sample{s}})
	}
	if err := db.commit(t.Context(), changes, Status{}, meter.Preferences{Resets: c.resets}, true); err != nil {
		t.Fatal(err)
	}
	ask := func(back int) Report {
		r := askCycle(t, db, Request{Desktop: true, Group: "model"}, c.readings[0].Group(), back)
		if r.Cycle.HasPrevious != (c.previous != nil) {
			t.Errorf("%d back: %+v", back, r.Cycle)
		}
		return r
	}
	if c.reason != "" {
		checkNoCycle(t, ask(0), c.reason)
	} else {
		checkCycle(t, ask(0), c.current)
	}
	switch {
	case c.previous != nil:
		checkCycle(t, ask(1), *c.previous)
	case c.reason == cycleUnverified:
		checkNoCycle(t, ask(1), cycleUnverified)
	default:
		checkNoCycle(t, ask(1), cycleNoPrevious)
	}
}

func checkCycle(t *testing.T, r Report, want cycleSpan) {
	t.Helper()
	if c := r.Cycle; !c.Available || !c.Start.Equal(hoursAgo(want.start)) || !c.Reset.Equal(hoursAgo(want.end)) {
		t.Errorf("%+v, want %v to %v", c, hoursAgo(want.start), hoursAgo(want.end))
	}
}

func loose(s meter.Sample) meter.Sample { s.Fixed = false; return s }

func TestQuotaCycleBounds(t *testing.T) {
	now, before := weekUntil("one", 1, 5, -48), weekUntil("one", 130, 90, 120)
	current, previous := cycleSpan{120, -48}, &cycleSpan{288, 120}
	for _, c := range []cycleCase{
		{name: "an old reading of a cycle that still runs", readings: []meter.Sample{weekUntil("one", 100, 5, -10)}, current: cycleSpan{158, -10}},
		{name: "seconds between the reported resets", readings: []meter.Sample{weekUntil("one", 130, 90, 120-2*second), weekUntil("one", 2, 5, -48-second), now}, current: current, previous: &cycleSpan{288 - 2*second, 120}},
		{name: "a gauge that fell within its cycle", readings: []meter.Sample{weekUntil("one", 3, 50, -48), now}, current: current},
		{name: "weeks without a reading", readings: []meter.Sample{weekUntil("one", 900, 50, 890), now}, current: current, previous: &cycleSpan{1058, 890}},
		{name: "a cycle that ended early, nobody knows when", readings: []meter.Sample{weekUntil("one", 200, 50, 190), weekUntil("one", 20, 70, -60), weekUntil("one", 1, 5, -160)}, current: cycleSpan{8, -160}, previous: &cycleSpan{358, 190}},
		{name: "a used window whose reset is not called fixed", readings: []meter.Sample{before, loose(now)}, current: current, previous: previous},
		{name: "unused windows that moved along", readings: []meter.Sample{weekUntil("one", 400, 0, 232), weekUntil("one", 300, 0, 132), now}, current: current},
		{name: "an unused week with a fixed reset", readings: []meter.Sample{weekUntil("one", 200, 0, 120), now}, current: current, previous: previous},
		{name: "older readings that disagree", readings: []meter.Sample{before, weekUntil("one", 130, 90, 125), now}, current: current},
		{name: "a reading of tomorrow", readings: []meter.Sample{now, weekUntil("one", -20, 5, -90)}, current: current},
	} {
		t.Run(c.name, c.check)
	}
}

func TestQuotaCycleWithoutACurrentOne(t *testing.T) {
	before, history := weekUntil("one", 130, 90, 120), weekUntil("one", 1, 20, -48)
	history.Origin = "claude_history"
	previous := &cycleSpan{288, 120}
	for _, c := range []cycleCase{
		{name: "a reset that has passed", readings: []meter.Sample{weekUntil("one", 20, 5, 5)}, reason: cyclePassed, previous: &cycleSpan{173, 5}},
		{name: "an unused window, whose reset moves", readings: []meter.Sample{before, loose(weekUntil("one", 1, 0, -167))}, reason: cycleNotStarted, previous: previous},
		{name: "no reset", readings: []meter.Sample{before, weekReading("one", 1, 20)}, reason: cycleNoReset, previous: previous},
		{name: "readings that disagree", readings: []meter.Sample{before, weekUntil("one", 1, 5, -48), weekUntil("one", 1, 5, -90)}, reason: cycleAmbiguous, previous: previous},
		{name: "an organization that no login attests", readings: []meter.Sample{history}, reason: cycleUnverified},
	} {
		t.Run(c.name, c.check)
	}
}

func TestQuotaCycleEndsAtAConfirmedReset(t *testing.T) {
	resets := []meter.Reset{{At: hoursAgo(50), Kind: "manual", Account: "one", Subscription: "claude", Pool: "claude", Minutes: weekMinutes, Before: 90}}
	before, previous := weekUntil("one", 60, 90, -10), &cycleSpan{158, 50}
	for _, c := range []cycleCase{
		{name: "read since", readings: []meter.Sample{before, weekUntil("one", 40, 5, -10)}, resets: resets, current: cycleSpan{50, -10}, previous: previous},
		{name: "not read since", readings: []meter.Sample{before}, resets: resets, reason: cycleAwaiting, previous: previous},
	} {
		t.Run(c.name, c.check)
	}
}

// checkNoCycle expects the windows alone, and no usage of any other range.
func checkNoCycle(t *testing.T, r Report, reason string) {
	t.Helper()
	c := r.Cycle
	if c.Available || c.Reason != reason || !c.Start.IsZero() || !c.Reset.IsZero() || r.Filter.From != nil || r.Filter.Until != nil {
		t.Errorf("%+v within %+v, want %s", c, r.Filter, reason)
	}
	if r.Totals.Count != 0 || len(r.Groups)+len(r.Usage)+len(r.Days)+len(r.Models)+len(r.ModelDays) != 0 || r.Expected != nil || r.MetricState != "not_requested" {
		t.Errorf("figures of another range: %+v %s", r.Totals, r.MetricState)
	}
	if len(r.Windows) == 0 || len(r.Found) == 0 || len(r.Catalog.Subscriptions) == 0 {
		t.Errorf("%d windows, %d subscriptions, %d in the catalog", len(r.Windows), len(r.Found), len(r.Catalog.Subscriptions))
	}
}

func TestQuotaCycleThatIsUnknown(t *testing.T) {
	db, week, _, _ := cycleStore(t)
	from := hoursAgo(500)
	for _, command := range cycleCommands {
		checkNoCycle(t, askCycle(t, db, Request{Command: command, Desktop: true, From: &from}, "nobody", 0), cycleUnknown)
	}
	for _, q := range []Request{{Command: "report"}, {Command: "economics", Desktop: true}, {Command: "windows"}, {Command: "activity"}, {CycleBack: 2}, {CycleBack: -1}} {
		q.CycleGroup, q.Now = week, instant
		if _, err := db.Query(t.Context(), q); !errors.Is(err, ErrFilter) {
			t.Errorf("%q, %d back: %v", q.Command, q.CycleBack, err)
		}
	}
	r, err := db.Query(t.Context(), Request{Command: "windows", Now: instant})
	if err != nil || len(r.Windows) != 3 || r.Cycle != nil {
		t.Fatal(r.Windows, err)
	}
	for _, w := range r.Windows {
		if w.CycleGroup == "" || w.CycleGroup != w.Group() {
			t.Errorf("a window without its group: %+v", w)
		}
	}
}

// noonOf is a day of 2026, on this machine's clock.
func noonOf(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 12, 0, 0, 0, time.Local)
}

func monthReading(at, reset time.Time) meter.Sample {
	used := 20.
	return meter.Sample{Period: "monthly", Client: "opencode", Subscription: "opencode-go", Account: "mine", Pool: "go", Minutes: 31 * 24 * 60, AsOf: at, Reset: reset, Used: &used, Fixed: true}
}

// A month begins at the reset that was read before it. A short month cannot tell
// the day by itself, and a reset that the calendar does not explain says nothing.
func TestQuotaCycleOfMonths(t *testing.T) {
	type days [2]time.Time
	jan31, feb28, mar31 := noonOf(1, 31), noonOf(2, 28), noonOf(3, 31)
	feb := monthReading(noonOf(2, 21), feb28)
	confirmed := func(at time.Time) []meter.Reset {
		return []meter.Reset{{At: at, Kind: "manual", Account: "mine", Subscription: "opencode-go", Pool: "go", Minutes: 31 * 24 * 60, Before: 90}}
	}
	for name, c := range map[string]struct {
		before   []meter.Sample
		now      meter.Sample
		resets   []meter.Reset
		began    time.Time // by schedule
		current  days
		previous days
	}{
		"both resets were read":       {[]meter.Sample{monthReading(noonOf(1, 20), jan31)}, feb, nil, jan31, days{jan31, feb28}, days{noonOf(0, 31), jan31}},
		"seconds apart":               {[]meter.Sample{monthReading(noonOf(1, 20), jan31.Add(time.Second))}, feb, nil, jan31.Add(time.Second), days{jan31.Add(time.Second), feb28}, days{noonOf(0, 31).Add(time.Second), jan31.Add(time.Second)}},
		"nothing before":              {nil, feb, nil, noonOf(1, 28), days{noonOf(1, 28), feb28}, days{}},
		"a month without a reading":   {[]meter.Sample{monthReading(noonOf(0, 20), noonOf(0, 31))}, feb, nil, noonOf(1, 28), days{noonOf(1, 28), feb28}, days{noonOf(-1, 30), noonOf(0, 31)}},
		"days that no calendar moves": {[]meter.Sample{monthReading(noonOf(1, 20), noonOf(1, 30))}, monthReading(noonOf(2, 21), noonOf(2, 27)), nil, noonOf(1, 27), days{noonOf(1, 27), noonOf(2, 27)}, days{}},
		"a month that was on already": {[]meter.Sample{monthReading(noonOf(1, 20), jan31), monthReading(noonOf(1, 29), feb28)}, feb, nil, noonOf(1, 28), days{noonOf(1, 28), feb28}, days{}},
		"the next one tells the day":  {[]meter.Sample{feb}, monthReading(noonOf(3, 9), mar31), nil, feb28, days{feb28, mar31}, days{jan31, feb28}},
		"a reset that was confirmed":  {[]meter.Sample{monthReading(noonOf(1, 20), jan31), monthReading(noonOf(2, 5), feb28)}, feb, confirmed(noonOf(2, 9)), jan31, days{noonOf(2, 9), feb28}, days{jan31, noonOf(2, 9)}},
		"one confirmed as it began":   {[]meter.Sample{monthReading(noonOf(1, 20), jan31), monthReading(jan31.Add(time.Second), feb28)}, feb, confirmed(jan31.Add(2 * time.Second)), jan31, days{jan31.Add(2 * time.Second), feb28}, days{noonOf(0, 31), jan31}},
	} {
		db := accountStore(t, meter.Preferences{Resets: c.resets}, append(c.before, c.now), nil)
		for back, want := range []days{c.current, c.previous} {
			r, err := db.Query(t.Context(), Request{Desktop: true, CycleGroup: feb.Group(), CycleBack: back, Now: c.now.AsOf})
			if err != nil {
				t.Fatal(err)
			}
			if got := r.Cycle; got.Available == want[0].IsZero() || !got.Start.Equal(want[0]) || !got.Reset.Equal(want[1]) {
				t.Errorf("%s, %d back: %+v, want %v", name, back, got, want)
			}
			if w := r.Windows[0]; !w.CycleBegan.Equal(c.began) || !w.CycleStart(c.resets).Equal(c.current[0]) {
				t.Errorf("%s: the window began %v and counts from %v", name, w.CycleBegan, w.CycleStart(c.resets))
			}
		}
	}
}

// A reset that was confirmed as the week began leaves no cycle of a second.
func TestQuotaCycleIsNeverEmpty(t *testing.T) {
	cycleCase{
		readings: []meter.Sample{weekUntil("one", 130, 90, 120), weekUntil("one", 120-second/2, 1, -48), weekUntil("one", 1, 5, -48)},
		resets:   []meter.Reset{{At: hoursAgo(120 - second), Kind: "manual", Account: "one", Subscription: "claude", Pool: "claude", Minutes: weekMinutes, Before: 90}},
		current:  cycleSpan{120 - second, -48}, previous: &cycleSpan{288, 120},
	}.check(t)
}

func TestQuotaCycleScopesSpeedsAndGaps(t *testing.T) {
	db := database(t)
	of := func(account string, ago float64, ms int64) []meter.Event {
		events := replies("m", hoursAgo(ago), 5, ms)
		for i := range events {
			events[i].ID, events[i].Creator, events[i].Connection = account+events[i].ID, account, "default"
		}
		return events
	}
	var events []meter.Event
	for _, more := range [][]meter.Event{of("one", 30, 10_000), of("two", 30, 2_000), of("one", 200, 5_000)} {
		events = append(events, more...)
	}
	unclear := stream{Client: "claude", Modified: instant.UnixNano(), Cursor: codex.Cursor{Skipped: 1, Reasons: map[string]int{"invalid_usage": 1}}}
	one := weekUntil("one", 1, 30, -48)
	save(t, db, change{key: "log", replace: true, state: unclear, events: events, windows: []meter.Sample{one, weekUntil("one", 130, 90, 120)}})
	for back, tps := range []float64{100, 200} {
		r := askCycle(t, db, Request{Command: "models", Desktop: true, Speeds: true, Group: "model"}, one.Group(), back)
		if len(r.Models) != 1 || r.Models[0].Writing == nil || !near(r.Models[0].Writing.TPS, tps) || r.Models[0].Writing.Replies != 5 {
			t.Fatalf("%d back: %+v", back, r.Models)
		}
		if len(r.SpeedDays) != 1 || !near(r.SpeedDays[0].TPS, tps) || r.Coverage.Gaps != 1 || r.Coverage.Requests != 5 || r.MetricState != "partial" {
			t.Errorf("%d back: %+v %+v", back, r.SpeedDays, r.Coverage)
		}
	}
}
