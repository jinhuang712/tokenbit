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
