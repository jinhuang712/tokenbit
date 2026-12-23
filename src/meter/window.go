package meter

import (
	"math"
	"slices"
	"strconv"
	"time"
)

// A sample is a gauge in percentage points. Replays are not extra samples.
type Sample struct {
	Period       string    `json:"period,omitempty"`
	Origin       string    `json:"origin,omitempty"`
	Profile      string    `json:"profile,omitempty"`
	Client       string    `json:"client"`
	Subscription string    `json:"subscription"`
	Account      string    `json:"account"`
	Pool         string    `json:"pool"`
	AsOf         time.Time `json:"as_of"`
	Reset        time.Time `json:"resets_at,omitzero"`
	Minutes      int64     `json:"window_minutes"`
	Used         *float64  `json:"used_percent"`
	Fixed        bool      `json:"fixed_reset"`
}

func (s Sample) Valid() bool {
	if s.Used == nil || !(*s.Used >= 0 && *s.Used <= 100) || s.AsOf.IsZero() || s.Minutes <= 0 || s.Minutes > 525600 {
		return false
	}
	return s.Reset.IsZero() || s.Reset.After(s.AsOf) && s.Reset.Sub(s.AsOf) <= time.Duration(s.Minutes+1)*time.Minute
}
func (s Sample) Group() string {
	key := s.Subscription + "|" + s.Account + "|" + s.Pool + "|" + strconv.FormatInt(s.Minutes, 10)
	// A desktop organization is not proof of a Claude Code login, even if a
	// manually chosen account label happens to equal its opaque identifier.
	if s.Origin == "claude_history" {
		key = "claude_history|" + key
	}
	return Hash(key)
}
func (s Sample) Key() string { return Hash(s.Group() + "|" + s.Reset.UTC().Format(time.RFC3339Nano)) }

type Window struct {
	Sample
	Key        string     `json:"key"`
	Stale      bool       `json:"stale"`
	Remaining  *float64   `json:"remaining_percent"`
	Reason     string     `json:"status"`
	Rate       float64    `json:"percentage_points_per_hour,omitempty"`
	Exhaust    *time.Time `json:"projected_exhaustion,omitempty"`
	GapSeconds int64      `json:"projected_gap_seconds,omitempty"`
	Risk       bool       `json:"risk"`
	Muted      bool       `json:"muted"`
	Alert      bool       `json:"-"`
}

const WindowTTL = 15 * time.Minute

const (
	// youngPart: a window younger than a twentieth has no pace yet.
	youngPart = 20
	// recentPart: a seventh of a week is a whole day, so nights even out.
	recentPart = 7
)

func (s Sample) Fresh(now time.Time) bool {
	return s.Valid() && !s.AsOf.After(now) && now.Sub(s.AsOf) <= WindowTTL && (s.Reset.IsZero() || s.Reset.After(now))
}

// Forecast one pool at a time, from its readings since the last known reset.
// An alert needs a rise between two readings that both foresee the end, so
// reading a cached gauge twice cannot corroborate a risk.
func Forecast(samples []Sample, since, now time.Time) Window {
	if len(samples) == 0 {
		return Window{Stale: true, Reason: "insufficient_samples"}
	}
	ordered := slices.Clone(samples)
	slices.SortStableFunc(ordered, func(a, b Sample) int { return b.AsOf.Compare(a.AsOf) })
	s := ordered[0]
	w := Window{Sample: s, Key: s.Key(), Reason: "insufficient_samples"}
	if s.Used != nil {
		remaining := 100 - *s.Used
		w.Remaining = &remaining
	}
	if reason := forecastPrecheck(s, w.Remaining, now); reason != "" {
		w.Stale = reason == "expired"
		w.Reason = reason
		return w
	}
	opened := s.Opened(since)
	rate, known := pace(ordered, opened)
	if !known {
		return w
	}
	w.Rate = max(rate, 0)
	w.Reason = "sufficient"
	at := s.emptyAt(rate)
	if at.IsZero() {
		return w
	}
	if !at.After(now) {
		w.Reason = "needs_refresh"
		return w
	}
	w.Exhaust = &at
	if !at.Before(s.Reset) {
		return w
	}
	w.Risk = true
	w.Reason = "before_reset"
	w.GapSeconds = int64(s.Reset.Sub(at).Seconds())
	before := ordered[1]
	rate, known = pace(ordered[1:], opened)
	prior := before.emptyAt(rate)
	w.Alert = at.Sub(now) <= time.Hour && *s.Used > *before.Used && known && !prior.IsZero() && prior.Before(s.Reset)
	return w
}

func forecastPrecheck(s Sample, remaining *float64, now time.Time) string {
	switch {
	case !s.Fresh(now):
		return "expired"
	case s.Reset.IsZero():
		return "reset_unreported"
	case *remaining == 0:
		return "exhausted"
	case !s.Fixed || s.Account == "":
		return "unverified_scope"
	default:
		return ""
	}
}

// Opened is when the window began, or the reset that emptied it since.
func (s Sample) Opened(since time.Time) time.Time {
	opened := s.Reset.Add(-s.length())
	if since.After(opened) {
		return since
	}
	return opened
}

// RecentSpan is how much of the window counts as recent.
func (s Sample) RecentSpan() time.Duration { return s.length() / recentPart }

func (s Sample) length() time.Duration { return time.Duration(s.Minutes) * time.Minute }

// pace is how fast a gauge moves, in points per hour: the slower of its
// average since the window opened and its average over the recent span. A
// gauge shows whole points, so two readings close together say little. The
// long average keeps one burst from passing for the habit of days, and the
// recent one ends a warning when the work pauses.
func pace(samples []Sample, opened time.Time) (float64, bool) {
	s := samples[0]
	age := s.AsOf.Sub(opened)
	if age < s.length()/youngPart {
		return 0, false
	}
	from, used, known := opened, 0.0, false
	for _, b := range samples[1:] {
		if !b.Valid() || !b.Fixed || b.Key() != s.Key() || b.AsOf.Before(opened) {
			break
		}
		known = true
		if s.AsOf.Sub(b.AsOf) >= s.RecentSpan() {
			from, used = b.AsOf, *b.Used
			break
		}
	}
	return min(*s.Used/age.Hours(), (*s.Used-used)/s.AsOf.Sub(from).Hours()), known
}

// emptyAt is when the rest runs out at a rate, zero when a whole window is
// not enough for that.
func (s Sample) emptyAt(rate float64) time.Time {
	if rate <= 0 {
		return time.Time{}
	}
	hours := (100 - *s.Used) / rate
	if hours > s.length().Hours() {
		return time.Time{}
	}
	return s.AsOf.Add(time.Duration(math.Round(hours*3600)) * time.Second)
}
