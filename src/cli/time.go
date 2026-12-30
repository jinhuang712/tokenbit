package cli

import (
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

func applyParsedBounds(q *index.Request, raw parsedFlags, now time.Time) error {
	if q.Command == "report" {
		a, b := index.WeekRange(now, raw.week)
		q.From, q.Until = &a, &b
	} else {
		var err error
		if q.From, err = parseTimeBound(raw.from, q.Command, now.Local()); err != nil {
			return err
		}
		if q.Until, err = parseTimeBound(raw.until, q.Command, now.Local()); err != nil {
			return err
		}
	}
	if q.From != nil && q.Until != nil && !q.From.Before(*q.Until) {
		return cliArgError{command: q.Command, reason: "--from must precede --until"}
	}
	return nil
}

// parseTimeBound reads a time. A date means its midnight in the zone of now,
// so that a day is the same day that the desktop shows.
func parseTimeBound(raw, command string, now time.Time) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	t, err := parseTime(raw, now)
	if err != nil {
		return nil, cliArgError{command: command, reason: "a time is today, yesterday, YYYY-MM-DD or RFC 3339"}
	}
	if (command == "economics" || command == "models") && !t.Equal(t.Truncate(time.Millisecond)) {
		return nil, cliArgError{command: command, reason: "timestamp exceeds millisecond precision"}
	}
	t = t.UTC()
	if t.Year() < minValidYear || t.Year() > maxValidYear {
		return nil, cliArgError{command: command, reason: "timestamp year out of range"}
	}
	return &t, nil
}

func parseTime(raw string, now time.Time) (time.Time, error) {
	switch raw {
	case "today":
		return index.Midnight(now), nil
	case "yesterday":
		return index.MidnightAfter(now, -1), nil
	}
	if d, err := time.Parse(time.DateOnly, raw); err == nil {
		return index.Midnight(time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, now.Location())), nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}
