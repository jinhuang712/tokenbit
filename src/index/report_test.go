package index

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestSummaryFinishAndFilterClause(t *testing.T) {
	s := Summary{Total: 200, Attributed: 150, Cached: 40, Denominator: 100, Priced: 1, Nano: 500_000_000}
	s.finish()
	if s.Unattributed != 50 || s.Attribution == nil || *s.Attribution != 0.75 || s.CacheHit == nil || *s.CacheHit != 0.4 || s.Estimate == nil || *s.Estimate != 0.5 {
		t.Fatalf("unexpected finished summary: %+v", s)
	}
	from := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	until := from.Add(time.Hour)
	clause, args := (Filter{Account: "acct", Creator: "unknown", From: &from, Until: &until}).clause()
	if len(args) != 4 || clause == "" {
		t.Fatalf("unexpected clause=%q args=%+v", clause, args)
	}
}

// The charts of the window are none of what the command line prints.
func TestChartsStayOutOfTheJSON(t *testing.T) {
	asJSON := func(r Report) string {
		t.Helper()
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	at := time.Date(2026, 5, 20, 9, 0, 0, 0, time.UTC)
	group := []Group{{Model: "one", Last: at, Total: 7}}
	charts := Report{IdleCycles: map[string]*QuotaCycle{"a": {Available: true}}, Days: group, Hourly: true, Usage: group, ModelDays: group, SpeedDays: []SpeedDay{{Model: "one", At: at, Replies: 5, TPS: 90}}}
	if got, want := asJSON(charts), asJSON(Report{}); got != want {
		t.Errorf("%s\ninstead of\n%s", got, want)
	}
	// A field that is added later has to say which of the two it is for.
	known := []string{"IdleCycles", "Accounts", "Days", "Hourly", "Usage", "ModelDays", "SpeedDays", "Settings", "Catalog", "quotaAll", "hinted", "divided", "exts", "looks"}
	for field := range reflect.TypeFor[Report]().Fields() {
		tag := field.Tag.Get("json")
		if hidden := tag == "-"; hidden != slices.Contains(known, field.Name) || tag == "" && !field.Anonymous {
			t.Errorf("%s has the tag %q", field.Name, tag)
		}
	}
}

func TestDaysBeginWhereTheClockSkipsMidnight(t *testing.T) {
	for zone, on := range map[string][2]int{"America/Santiago": {9, 6}, "America/Havana": {3, 8}, "Atlantic/Azores": {3, 29}, "Asia/Beirut": {3, 29}} {
		clock, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		at := func(day, hour int) time.Time {
			return time.Date(2026, time.Month(on[0]), on[1]+day, hour, 0, 0, 0, clock)
		}
		for day, begins := range map[int]int{-1: 0, 0: 1, 1: 0, 2: 0} {
			for _, hour := range []int{1, 12, 23} {
				got := Midnight(at(day, hour))
				if got.Day() != at(day, 12).Day() || got.Hour() != begins || !got.Equal(MidnightAfter(at(day-1, hour), 1)) || !got.Equal(MidnightAfter(at(day+9, hour), -9)) {
					t.Errorf("%s: the day of %v begins at %v", zone, at(day, hour), got)
				}
			}
		}
		if length := Midnight(at(1, 12)).Sub(Midnight(at(0, 12))); length != 23*time.Hour {
			t.Error(zone, "the day has", length)
		}
	}
}

// Where the clock goes back to midnight, the day begins with the first one.
func TestDaysBeginWithTheFirstMidnight(t *testing.T) {
	for zone, first := range map[string]time.Time{ // days of 25 hours
		"Asia/Amman":       time.Date(2021, 10, 28, 21, 0, 0, 0, time.UTC), // midnight comes twice
		"America/Havana":   time.Date(2024, 11, 3, 4, 0, 0, 0, time.UTC),
		"Atlantic/Azores":  time.Date(2024, 10, 27, 0, 0, 0, 0, time.UTC),
		"Asia/Beirut":      time.Date(2024, 10, 25, 21, 0, 0, 0, time.UTC), // the last hour does
		"America/Santiago": time.Date(2024, 4, 6, 3, 0, 0, 0, time.UTC),
	} {
		clock, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		for half := range 50 {
			at := first.Add(time.Duration(half) * 30 * time.Minute).In(clock)
			if got := Midnight(at); !got.Equal(first) || !MidnightAfter(at, 1).Equal(first.Add(25*time.Hour)) || !MidnightAfter(at, -1).Equal(first.Add(-24*time.Hour)) {
				t.Errorf("%s: the day of %v begins at %v", zone, at, got)
			}
		}
		if got := MidnightAfter(first.Add(-time.Nanosecond).In(clock), 1); !got.Equal(first) {
			t.Errorf("%s: the day after begins at %v", zone, got)
		}
	}
}
