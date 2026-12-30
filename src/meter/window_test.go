package meter

import (
	"testing"
	"time"
)

func TestCycleStart(t *testing.T) {
	end := segmentTime.Add(2 * time.Hour)
	five := segmentSample(0, 40, end) // which began three hours before the reading
	began := end.Add(-5 * time.Hour)
	month := five
	month.Period, month.Minutes, month.Reset = "monthly", 31*24*60, time.Date(2026, 3, 31, 9, 0, 0, 0, time.Local)
	other := segmentReset(segmentTime.Add(-time.Hour), "manual", 80, 0)
	other.Account = "another"
	at := func(ago time.Duration) Reset { return segmentReset(segmentTime.Add(-ago), "manual", 80, 0) }
	history := five
	history.Origin = "claude_history" // no confirmed reset is of an organization
	for name, c := range map[string]struct {
		sample Sample
		resets []Reset
		want   time.Time
	}{
		"a whole window":              {five, nil, began},
		"a short month":               {month, nil, time.Date(2026, 2, 28, 9, 0, 0, 0, time.Local)},
		"no reset time":               {segmentSample(0, 40, time.Time{}), []Reset{at(time.Hour)}, time.Time{}},
		"the last confirmed reset":    {five, []Reset{at(time.Hour), at(2 * time.Hour)}, segmentTime.Add(-time.Hour)},
		"one at the reading":          {five, []Reset{at(0)}, segmentTime},
		"one after the reading":       {five, []Reset{at(-time.Minute)}, began},
		"one of the window before":    {five, []Reset{at(4 * time.Hour)}, began},
		"one of another account":      {five, []Reset{other}, began},
		"one for a mere organization": {history, []Reset{at(time.Hour)}, began},
	} {
		if got := c.sample.CycleStart(c.resets); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestMonthUntil(t *testing.T) {
	was := time.Local
	t.Cleanup(func() { time.Local = was })
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	time.Local = la
	noon := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 12, 0, 0, 0, la) }
	utc := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct{ reset, next, want time.Time }{
		"a short month":             {noon(1, 31), noon(2, 28), noon(0, 31)},
		"the 30th":                  {noon(1, 30), noon(2, 28), noon(0, 30)},
		"after a short month":       {noon(2, 28), noon(3, 31), noon(1, 31)},
		"thirty days":               {noon(3, 31), noon(4, 30), noon(2, 28)},
		"across a change of clocks": {noon(2, 10), noon(3, 10), noon(1, 10)},
		"midnight in UTC":           {utc(1, 31), utc(2, 28), utc(0, 31)},
		"seconds before midnight":   {utc(1, 31).Add(-time.Second), utc(2, 28), utc(0, 31).Add(-time.Second)},
		"not the end of February":   {noon(1, 30), noon(2, 27), time.Time{}},
		"a day later":               {noon(1, 11), noon(2, 10), time.Time{}},
		"an hour later":             {noon(1, 10).Add(time.Hour), noon(2, 10), time.Time{}},
		"two months":                {noon(1, 31), noon(3, 31), time.Time{}},
		"the same reset":            {noon(2, 28), noon(2, 28), time.Time{}},
		"no next one":               {noon(2, 28), time.Time{}, time.Time{}},
	} {
		if got, ok := MonthUntil(c.reset, c.next); !got.Equal(c.want) || ok == c.want.IsZero() {
			t.Errorf("%s: %v %v, want %v", name, got, ok, c.want)
		}
	}
}
