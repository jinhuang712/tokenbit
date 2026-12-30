package index

import (
	"strconv"
	"time"
)

// Days and hours are those of this machine's clock, as in the desktop. The
// query groups by quarter hours, which every time zone's days and hours are
// made of, and the rows are joined here.
const (
	dayKey      = time.DateOnly
	hourKey     = "2006-01-02T15:00Z07:00"
	quarterHour = "CAST(stamp/900000 AS TEXT)"
)

func timeKeyLayout(group string) string {
	switch group {
	case "day":
		return dayKey
	case "hour":
		return hourKey
	}
	return ""
}

func localKey(quarter, layout string) (string, error) {
	n, err := strconv.ParseInt(quarter, 10, 64)
	if err != nil {
		return "", err
	}
	return time.UnixMilli(n * trendBucketMS).Local().Format(layout), nil
}

// HourStart is when the hour of a time began, on the clock of its time zone.
func HourStart(t time.Time) time.Time {
	past := time.Duration(t.Minute())*time.Minute + time.Duration(t.Second())*time.Second + time.Duration(t.Nanosecond())
	return t.Add(-past)
}

// ChartStart is where a chart of hours begins for a range from from up to now.
// Today goes back over the end of yesterday, so that its chart has a day of
// hours at any time. A day of 25 hours keeps them all. The chart begins whole
// hours before midnight, also where the clock changes by half of one.
func ChartStart(from, now time.Time) time.Time {
	start := HourStart(now).Add(-(hoursPerDay - 1) * time.Hour)
	if !from.Equal(Midnight(now)) || !start.Before(from) {
		return from
	}
	return from.Add(-from.Sub(start).Truncate(time.Hour))
}

// joinSameKey adds g to the last row when both belong to the same day or hour.
// Rows arrive newest first, so those of one key are neighbours.
func joinSameKey(rows []Group, g Group) []Group {
	if n := len(rows); n > 0 && rows[n-1].Key == g.Key {
		rows[n-1].add(g.Summary)
		rows[n-1].finish()
		return rows
	}
	return append(rows, g)
}
