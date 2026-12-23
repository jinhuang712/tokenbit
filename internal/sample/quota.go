package sample

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

// The quota of the developer follows from the logs: what was spent since a
// window opened, as a part of what the window lets through.

type window struct {
	length time.Duration
	limit  float64       // in dollars
	left   time.Duration // until the running one starts again
}

// quota is what a tool tells about its subscription.
type quota struct {
	subscription, client, pool string
	windows                    []window
}

// start is when the window that holds at opened.
func (w window) start(now, at time.Time) time.Time {
	last := now.Add(w.left - w.length)
	return last.Add(-w.length * time.Duration(math.Ceil(float64(last.Sub(at))/float64(w.length))))
}

// spend is what a reply cost at the prices of the API, with all before it.
type spend struct {
	at    time.Time
	usd   float64
	until float64
}

type spending []spend // oldest first

func newMeter(sessions []session) spending {
	var out spending
	for _, one := range sessions {
		for _, r := range one.replies {
			if nano, _ := (meter.Preferences{}).Estimate(meter.Event{Model: one.model, At: r.at, Tokens: r.tokens()}); nano != nil {
				out = append(out, spend{at: r.at, usd: float64(*nano) / 1e9})
			}
		}
	}
	slices.SortFunc(out, func(a, b spend) int { return a.at.Compare(b.at) })
	var sum float64
	for i := range out {
		sum += out[i].usd
		out[i].until = sum
	}
	return out
}

// before is what was spent until then.
func (s spending) before(at time.Time) float64 {
	i := sort.Search(len(s), func(i int) bool { return s[i].at.After(at) })
	if i == 0 {
		return 0
	}
	return s[i-1].until
}

// share is the used part of a window, in whole percents as the tools tell it.
func (s spending) share(w window, from, until time.Time) float64 {
	return min(math.Round((s.before(until)-s.before(from))/w.limit*100), 97)
}

// gauge keeps readings of the windows of a tool that has none in its logs.
func (h *Home) gauge(sessions []session, q quota) {
	const every, history, fresh = 4 * time.Hour, 35 * 24 * time.Hour, 6 * minute
	spent := newMeter(sessions)
	for at := h.Now.Add(-history); at.Before(h.Now); at = at.Add(every) {
		h.read(q, spent, at)
	}
	h.read(q, spent, h.Now.Add(-fresh))
}

func (h *Home) read(q quota, spent spending, at time.Time) {
	for _, w := range q.windows {
		start := w.start(h.Now, at)
		used := spent.share(w, start, at)
		h.windows = append(h.windows, meter.Sample{
			Client: q.client, Subscription: q.subscription, Account: codex.Hash(account), Pool: q.pool, AsOf: at.UTC(),
			Reset: start.Add(w.length).UTC(), Minutes: int64(w.length / minute), Used: &used, Fixed: true,
		})
	}
}
