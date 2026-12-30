package index

import (
	"context"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

// When an adapter has its next turn. A failure of the adapter holds all of it
// up, and a failure with one of its sources only that one.

const (
	extFirstBackoff = 30 * time.Second
	extMaxBackoff   = 15 * time.Minute
	extShare        = 10 // changes of files may keep an adapter busy a tenth of the time
	maxExtFailures  = 32 // in a row, as far as they are counted
	maxDoublings    = 5  // after which a wait is as long as it gets
)

// extRest is how long a source is left alone after so many failures.
type extRest struct {
	failures int
	until    time.Time
}

// extSlot is an adapter that is on, and when its next turn is.
type extSlot struct {
	reg      adapter.RegisteredAdapter
	reader   extReader
	watch    []string
	next     time.Time
	holds    time.Time // no change of a file brings a turn before this
	failures int       // of the adapter as a whole
	rests    map[extSource]extRest
	urgent   bool               // somebody asked for the next turn
	cancel   context.CancelFunc // of the turn that is under way
	during   extCall            // what called for another one since it began
}

// extCall is what calls for a turn.
type extCall int

const (
	extQuiet   extCall = iota // nothing
	extChanged                // something changed on the disk
	extAsked                  // somebody asked, and need not wait
)

// backoff doubles with each failure in a row.
func backoff(failures int) time.Duration {
	return min(extMaxBackoff, extFirstBackoff<<min(failures-1, maxDoublings))
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// want brings the next turn forward. What somebody asks for waits for nothing.
func (slot *extSlot) want(at time.Time, call extCall) {
	if slot.cancel != nil {
		slot.during = max(slot.during, call)
		return
	}
	if call == extAsked {
		slot.urgent = true
	} else if at.Before(slot.holds) {
		at = slot.holds
	}
	slot.next = earlier(slot.next, at)
}

// resting lists the sources that the turn which begins now leaves alone. None
// does when somebody asked for it.
func (slot *extSlot) resting(now time.Time) map[extSource]bool {
	out := map[extSource]bool{}
	for src, rest := range slot.rests {
		if !slot.urgent && rest.until.After(now) {
			out[src] = true
		}
	}
	slot.urgent = false
	return out
}

// record plans the next turn after one that took so long.
func (slot *extSlot) record(now time.Time, took time.Duration, res extResult) {
	during := slot.during
	slot.cancel, slot.during = nil, extQuiet
	if res.looked {
		slot.watch = res.watch
	}
	if res.err != nil {
		slot.failures = min(slot.failures+1, maxExtFailures)
		slot.holds = now.Add(backoff(slot.failures))
		slot.next = slot.holds
	} else {
		slot.failures, slot.holds = 0, now.Add(took*(extShare-1))
		slot.next = earlier(now.Add(extPeriod), slot.restSources(now, res))
	}
	if res.more && res.err == nil {
		slot.next = earlier(slot.next, slot.holds) // the rest of it, after a pause
	}
	if during != extQuiet {
		slot.want(now.Add(extDebounce), during)
	}
}

// restSources leaves the sources alone for a while that could not be read, and
// says when the first of them is due. The others go on as if nothing happened.
func (slot *extSlot) restSources(now time.Time, res extResult) time.Time {
	rests := map[extSource]extRest{}
	for src := range res.resting {
		rests[src] = slot.rests[src]
	}
	for src, err := range res.sources {
		if err != nil {
			n := min(slot.rests[src].failures+1, maxExtFailures)
			rests[src] = extRest{n, now.Add(backoff(n))}
		}
	}
	slot.rests = rests
	due := now.Add(extPeriod)
	for _, rest := range rests {
		due = earlier(due, rest.until)
	}
	if due.Before(slot.holds) {
		return slot.holds
	}
	return due
}
