package quota

import (
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// A status line is drawn again without a new answer, by every terminal that is
// open, also by one that last heard of an earlier login. What tells news from
// a redraw is the time of the answer. Without one, only the numbers do.
//
// A reading has two times for that reason. Captured says how fresh its counter
// is, and AnsweredAt which of two terminals heard later of the login.

// claudeWriterLead is how far a writer can be behind another one that read its
// input later. A record that is further ahead is of a clock that was set back.
const claudeWriterLead = time.Minute

// answered dates a capture by the last answer in its transcript. Numbers that
// no answer of that time can have are of one that is not written down yet, so
// these keep the time of the status line.
func (c claudeCapture) answered(at time.Time) claudeCapture {
	if at.IsZero() {
		return c
	}
	dated := c
	for _, window := range [...]struct {
		reading **claudeReading
		minutes int64
	}{{&dated.FiveHour, 300}, {&dated.SevenDay, 10080}} {
		if *window.reading == nil {
			continue
		}
		r := claudeReading{claudeUsage: (*window.reading).claudeUsage, Captured: at.UTC(), AnsweredAt: at.UTC()}
		if r.corrupt(at, window.minutes) {
			return c
		}
		*window.reading = &r
	}
	return dated
}

// caughtUp is now for a writer that follows this capture: its latest time, if
// another writer read its input a moment later and yet was the first to write.
func (c claudeCapture) caughtUp(now time.Time) time.Time {
	latest := now
	for _, r := range c.readings() {
		latest = laterOf(latest, laterOf(r.Captured, r.AnsweredAt))
	}
	if latest.Sub(now) > claudeWriterLead {
		return now
	}
	return latest
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// after is what is known once a capture follows another.
func (c claudeCapture) after(previous claudeCapture, now time.Time) claudeCapture {
	if c.Organization != "" && previous.Organization != "" && c.Organization != previous.Organization {
		// The windows of two logins never stand side by side.
		if !c.succeeds(previous, now) {
			return previous
		}
		c.SwitchedAt = c.firstAnswer(now)
		return c
	}
	turn := claudeTurn{
		now:        now,
		switchedAt: previous.SwitchedAt,
		older:      c.olderThan(previous),
		nameless:   previous.Organization == "",
		foreign:    c.contradicts(previous, now),
	}
	merged := claudeCapture{
		Source:     c.Source,
		SwitchedAt: previous.SwitchedAt,
		FiveHour:   turn.pick(previous.FiveHour, c.FiveHour),
		SevenDay:   turn.pick(previous.SevenDay, c.SevenDay),
	}
	merged.Organization = c.sharedLogin(previous, merged)
	return merged
}

// succeeds reports that a capture is of the login that the owner changed to,
// and no redraw of what a terminal heard under the earlier one. An answer has
// to be later than all that is on record. Without one, only other numbers tell,
// and these never do against an answer whose window still runs.
func (c claudeCapture) succeeds(previous claudeCapture, now time.Time) bool {
	if c.isAnswered() {
		return c.laterThan(previous)
	}
	answered := func(p *claudeReading) bool { return p.isAnswered() && !p.ended(now) }
	if c.olderThan(previous) || slices.ContainsFunc(previous.readings(), answered) {
		return false
	}
	differs := func(p, r *claudeReading) bool {
		return r != nil && (p.ended(now) || r.Reset != p.Reset || *r.Used > *p.Used)
	}
	return differs(previous.FiveHour, c.FiveHour) || differs(previous.SevenDay, c.SevenDay)
}

// sharedLogin names the login of what became of two captures. Where only one of
// them names its login, that holds for the readings of the other as far as they
// are of the same windows. An old answer that is drawn again names nobody: the
// owner may have logged in to another account since.
func (c claudeCapture) sharedLogin(previous, merged claudeCapture) string {
	redrawn := c.isAnswered() && !c.laterThan(previous)
	switch {
	case c.Organization == previous.Organization:
		return c.Organization
	case c.Organization != "" && !redrawn && c.covers(merged):
		return c.Organization
	case previous.covers(merged):
		return previous.Organization
	}
	return ""
}

func (c claudeCapture) readings() []*claudeReading {
	return slices.DeleteFunc([]*claudeReading{c.FiveHour, c.SevenDay}, func(r *claudeReading) bool { return r == nil })
}

func (c claudeCapture) isAnswered() bool {
	return slices.ContainsFunc(c.readings(), (*claudeReading).isAnswered)
}

// firstAnswer is the earliest answer that a capture is of, or now without one.
func (c claudeCapture) firstAnswer(now time.Time) time.Time {
	first := now.UTC()
	for _, r := range c.readings() {
		if r.isAnswered() && r.AnsweredAt.Before(first) {
			first = r.AnsweredAt
		}
	}
	return first
}

// laterThan reports that a capture is of an answer after all that another one
// has on record, and also after a counter in it that rose without an answer.
func (c claudeCapture) laterThan(other claudeCapture) bool {
	return !slices.ContainsFunc(c.readings(), func(r *claudeReading) bool {
		return slices.ContainsFunc(other.readings(), func(o *claudeReading) bool {
			return !r.AnsweredAt.After(laterOf(o.Captured, o.AnsweredAt))
		})
	})
}

// olderThan reports that a capture is of an answer before one of another one,
// or that its status line was drawn earlier where it names no answer.
func (c claudeCapture) olderThan(other claudeCapture) bool {
	return slices.ContainsFunc(c.readings(), func(r *claudeReading) bool {
		return slices.ContainsFunc(other.readings(), func(o *claudeReading) bool {
			return r.isAnswered() && r.AnsweredAt.Before(o.told()) || r.isDrawnBefore(o)
		})
	})
}

// covers reports that a capture has every window of another one, with the same
// resets. Two logins hardly ever share these to the second.
func (c claudeCapture) covers(other claudeCapture) bool {
	same := func(a, b *claudeReading) bool { return b == nil || a != nil && a.Reset == b.Reset }
	return same(c.FiveHour, other.FiveHour) && same(c.SevenDay, other.SevenDay)
}

// contradicts reports a window that runs on both sides and ends at another time
// on each. One login has one end for it, so the captures are of two of them,
// even if both were drawn while the same one was on record.
func (c claudeCapture) contradicts(other claudeCapture, now time.Time) bool {
	differs := func(a, b *claudeReading) bool {
		return !a.ended(now) && !b.ended(now) && !meter.SameWindowReset(time.Unix(a.Reset, 0), time.Unix(b.Reset, 0))
	}
	return differs(c.FiveHour, other.FiveHour) || differs(c.SevenDay, other.SevenDay)
}

// claudeTurn is how one capture stands to the one before it, as long as no two
// logins are known to be involved.
type claudeTurn struct {
	now        time.Time
	switchedAt time.Time // when the login of the previous one took over, if known
	older      bool      // the next one is of an earlier answer
	nameless   bool      // the previous one names no login
	foreign    bool      // the two contradict each other
}

func (t claudeTurn) pick(previous, next *claudeReading) *claudeReading {
	switch {
	case next != nil && t.takes(previous, next):
		return next
	case previous.ended(t.now):
		return nil
	case next == nil:
		return previous
	case t.rises(previous, next):
		return &claudeReading{claudeUsage: next.claudeUsage, Captured: t.now.UTC(), AnsweredAt: laterOf(previous.AnsweredAt, next.AnsweredAt)}
	}
	return previous.outlasting(next)
}

// takes reports that a reading replaces the previous one of its window as it is.
// A window that is not on record takes nothing without an answer from a capture
// whose other window is of another login.
func (t claudeTurn) takes(previous, next *claudeReading) bool {
	switch {
	case previous.ended(t.now):
		return !t.older && (!t.foreign || next.isAnswered())
	case next.isAnswered():
		return next.AnsweredAt.After(previous.told()) && (!previous.isAnswered() || t.takesLater(previous, next))
	}
	return !previous.isAnswered() && !next.isDrawnBefore(previous) && t.takesUndated(previous, next)
}

// takesLater is for a reading of a later answer. Only a lower counter of a
// window that still counts is refused: a session that runs beside may not have
// heard of the latest one. Nor has an answer from before the counter rose.
func (t claudeTurn) takesLater(previous, next *claudeReading) bool {
	if next.Reset != previous.Reset {
		return true
	}
	heard := *next.Used >= *previous.Used || t.now.Sub(previous.Captured) > meter.WindowTTL
	return heard && next.AnsweredAt.After(previous.Captured)
}

// takesUndated is for two readings that name no answer, where neither the age
// of the next one nor an unchanged counter is any news. After a confirmed
// switch, a contradictory reset on a running window is a redraw of the earlier
// login rather than a rollover.
func (t claudeTurn) takesUndated(previous, next *claudeReading) bool {
	if !t.switchedAt.IsZero() && t.foreign {
		return false
	}
	// An earlier reset is of another login. Without a login on record, only the
	// age of a capture tells that it is the one that no longer counts.
	replaced := t.nameless && t.now.Sub(previous.Captured) > meter.WindowTTL
	return replaced && next.Reset < previous.Reset || next.exceeds(previous)
}

func (r *claudeReading) isAnswered() bool { return !r.AnsweredAt.IsZero() }

// told is when a reading was last news to the terminal that drew it.
func (r *claudeReading) told() time.Time {
	if r.isAnswered() {
		return r.AnsweredAt
	}
	return r.Captured
}

// isDrawnBefore reports a reading without an answer whose writer was late: what
// is on record was drawn after it.
func (r *claudeReading) isDrawnBefore(other *claudeReading) bool {
	return !r.isAnswered() && r.Captured.Before(other.Captured)
}

// rises reports that a counter went up with no new answer, as it does while
// subagents work, whichever terminal shows it. It is as new as its status line
// then. The same answer with a later window is such news too. An answer from
// before the login took over is of the earlier one, even if both logins have
// the same reset.
func (t claudeTurn) rises(previous, next *claudeReading) bool {
	switch {
	case next.isAnswered() && next.AnsweredAt.Before(t.switchedAt):
		return false
	case next.Reset == previous.Reset:
		return *next.Used > *previous.Used && !next.isDrawnBefore(previous) && !t.foreign
	}
	return next.Reset > previous.Reset && next.isAnswered() && next.AnsweredAt.Equal(previous.AnsweredAt)
}

// outlasting keeps a reading against another one, and still notes the answer of
// that one. After a change of login, its terminal must not seem to have heard
// anything since.
func (r *claudeReading) outlasting(next *claudeReading) *claudeReading {
	if !r.isAnswered() || !next.AnsweredAt.After(r.AnsweredAt) {
		return r
	}
	kept := *r
	kept.AnsweredAt = next.AnsweredAt
	return &kept
}

// ended also holds for a window that is not on record.
func (r *claudeReading) ended(now time.Time) bool {
	return r == nil || !now.Before(time.Unix(r.Reset, 0))
}

func (r *claudeReading) exceeds(previous *claudeReading) bool {
	return retainedClaudeReading(previous, r) == r
}

func retainedClaudeReading(previous, incoming *claudeReading) *claudeReading {
	// Concurrent sessions can redraw older status lines out of order. A
	// lower counter is not evidence of a new window without a later reset.
	if incoming == nil || previous != nil && (incoming.Reset < previous.Reset || incoming.Reset == previous.Reset && *incoming.Used <= *previous.Used) {
		return previous
	}
	return incoming
}
