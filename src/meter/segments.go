package meter

import (
	"slices"
	"time"
)

const (
	resetTolerance = 2 * time.Second
	dipRecovery    = 10 * time.Minute
)

// SameReset reports whether two known reset timestamps identify the same
// scheduled boundary despite small differences in the reported clock.
func SameReset(a, b time.Time) bool {
	return !a.IsZero() && !b.IsZero() && a.Sub(b).Abs() <= resetTolerance
}

// Compare every reading at one observation time. The reset tolerance must
// hold across the whole set, including when the first reading is in the middle.
type WindowAgreement struct {
	First                       Sample
	EarliestReset, latestReset  time.Time
	usedConflict, ResetConflict bool
}

func (w *WindowAgreement) Add(a Sample) {
	if w.First.Used == nil {
		w.First, w.EarliestReset, w.latestReset = a, a.Reset, a.Reset
		return
	}
	if a.Reset.Before(w.EarliestReset) {
		w.EarliestReset = a.Reset
	}
	if a.Reset.After(w.latestReset) {
		w.latestReset = a.Reset
	}
	w.usedConflict = w.usedConflict || *w.First.Used != *a.Used
	w.ResetConflict = w.ResetConflict || w.First.Fixed != a.Fixed || !SameWindowReset(w.EarliestReset, w.latestReset)
}

func (w WindowAgreement) Conflicted() bool {
	return w.usedConflict || w.ResetConflict
}

func SameWindowReset(a, b time.Time) bool {
	return a.Equal(b) || SameReset(a, b)
}

// Segment is one uninterrupted part of a quota window. Start and End bound
// attribution, while First and Last bound the available calibration evidence.
// A confirmed reset may provide evidence at an otherwise exclusive End.
type Segment struct {
	Start                       time.Time
	End                         time.Time
	First                       Sample
	Last                        Sample
	Reason                      string
	Reset                       *Reset
	Samples                     int // Accepted gauge observations, excluding explicit reset anchors.
	Dips                        int // Readings that fell temporarily and recovered within the same schedule.
	Uncertain                   bool
	FirstConflict, LastConflict bool // Conflicting readings at a segment boundary.
	Active                      bool
}

// SplitQuota segments observations in ascending time order for a single
// account, subscription, pool, window length and origin.
func SplitQuota(samples []Sample, resets []Reset, now time.Time) []Segment {
	readings := samples
	for i, a := range samples {
		if a.AsOf.After(now) {
			readings = samples[:i]
			break
		}
		if !a.Valid() {
			readings = slices.DeleteFunc(slices.Clone(samples), func(v Sample) bool { return !v.Valid() || v.AsOf.After(now) })
			break
		}
	}
	if len(readings) == 0 {
		return nil
	}

	scope := readings[0]
	var recorded []Reset
	for _, reset := range resets {
		if reset.Valid() && reset.Matches(scope) && !reset.At.After(now) {
			recorded = append(recorded, reset)
		}
	}
	slices.SortStableFunc(recorded, func(a, b Reset) int { return a.At.Compare(b.At) })

	var split quotaSegments
	for i := range recorded {
		reset := &recorded[i]
		n := 0
		for n < len(readings) && readings[n].AsOf.Before(reset.At) {
			n++
		}
		split.read(readings[:n])
		split.record(reset, scope)
		readings = readings[n:]
	}
	split.read(readings)
	if !split.current.Start.IsZero() {
		next := split.current.scheduledReset()
		split.current.Active = next.IsZero() || next.After(now)
		end := now
		if !split.current.Active {
			end = next
		}
		split.close(end)
	}
	return split.finished
}

type quotaSegments struct {
	finished []Segment
	current  Segment
}

func (s *quotaSegments) close(end time.Time) {
	// An explicit reset is a time boundary for local requests even while
	// the provider has not supplied a post-reset gauge.
	s.current.End = end
	s.finished = append(s.finished, s.current)
}

func (s *quotaSegments) record(reset *Reset, scope Sample) {
	current := &s.current
	if !current.Start.IsZero() {
		end := reset.At
		next := current.scheduledReset()
		if !next.IsZero() && next.Before(end) && !SameReset(next, end) {
			end = next
		} else if current.Samples > 0 {
			current.Uncertain = current.Uncertain || reset.Before < *current.Last.Used
			current.Last.AsOf = reset.At
			current.Last.Used = &reset.Before
			current.LastConflict = false
		}
		s.close(end)
	}

	scope.AsOf, scope.Used = reset.At, &reset.After
	scope.Reset, scope.Fixed = time.Time{}, false
	s.current = Segment{Start: reset.At, First: scope, Last: scope, Reason: reset.Kind, Reset: reset}
}

func fixedReset(sample Sample) time.Time {
	if sample.Fixed {
		return sample.Reset
	}
	return time.Time{}
}

// FixedSchedule requires both endpoints to identify the same reported reset.
func (s Segment) FixedSchedule() bool {
	return s.First.Fixed && s.Last.Fixed && SameReset(s.First.Reset, s.Last.Reset)
}

func (s Segment) scheduledReset() time.Time {
	first := fixedReset(s.First)
	if first.After(s.Last.AsOf) {
		return first
	}
	return fixedReset(s.Last)
}

func (s *quotaSegments) read(readings []Sample) {
	var tie WindowAgreement
	for i, sample := range readings {
		if s.current.Start.IsZero() {
			s.startObserved(sample)
			continue
		}
		if s.current.Samples == 0 {
			s.attachFirstAfterReset(sample)
			continue
		}
		if sample.AsOf.Equal(s.current.Last.AsOf) {
			s.handleTie(&tie, sample, readings[i+1:])
			continue
		}
		if s.step(sample, readings[i+1:]) {
			continue
		}
		s.current.Last = sample
		s.current.LastConflict = false
		s.current.Samples++
	}
}

func (s *quotaSegments) startObserved(sample Sample) {
	s.current = Segment{Start: sample.AsOf, First: sample, Last: sample, Reason: "observed", Samples: 1}
}

func (s *quotaSegments) attachFirstAfterReset(sample Sample) {
	current := &s.current
	next := fixedReset(sample)
	maxWindow := time.Duration(sample.Minutes+1) * time.Minute
	// A later window may have passed wholly unobserved after the reset.
	// Use the nominal duration only to reject an old anchor.
	if !next.IsZero() && next.Sub(current.Start) > maxWindow {
		s.close(current.Start)
		s.startObserved(sample)
		return
	}
	current.First.Reset, current.First.Fixed = sample.Reset, sample.Fixed
	current.Uncertain = *sample.Used < *current.First.Used
	current.Last, current.Samples = sample, 1
}

func (s *quotaSegments) handleTie(tie *WindowAgreement, sample Sample, following []Sample) {
	current := &s.current
	first := fixedReset(current.First)
	same := SameReset(first, fixedReset(sample))
	if !tie.First.AsOf.Equal(sample.AsOf) {
		*tie = WindowAgreement{}
		tie.Add(current.Last)
	}
	tie.Add(sample)
	// Parallel Codex sessions can report neighboring values at the same
	// millisecond. Ignore an interior tie only after later corroboration.
	if same && !tie.ResetConflict && current.First.AsOf.Before(sample.AsOf) && *sample.Used != *current.Last.Used &&
		max(*sample.Used, *current.Last.Used)-min(*sample.Used, *current.Last.Used) <= 3 &&
		recovers(following, sample, first, max(*sample.Used, *current.Last.Used)) {
		current.Dips++
		return
	}
	if tie.Conflicted() {
		current.Uncertain = true
		current.LastConflict = true
		if current.Reset == nil && current.First.AsOf.Equal(sample.AsOf) {
			current.FirstConflict = true
		}
	}
}

func (s *quotaSegments) step(sample Sample, following []Sample) (ignored bool) {
	current := &s.current
	first := fixedReset(current.First)
	next := fixedReset(sample)
	same := SameReset(first, next)
	if same && isRecoverableDip(sample, *current.Last.Used, first, following) {
		current.Dips++
		return true
	}
	reason, start, end := s.classifyTransition(sample, first, next, same)
	if reason != "" {
		s.close(end)
		s.current = Segment{Start: start, First: sample, Reason: reason, Uncertain: reason == "uncertain"}
	}
	return false
}

func isRecoverableDip(sample Sample, prevUsed float64, scheduled time.Time, following []Sample) bool {
	return *sample.Used < prevUsed && prevUsed-*sample.Used <= 3 && recovers(following, sample, scheduled, prevUsed)
}

func (s *quotaSegments) classifyTransition(sample Sample, first, next time.Time, same bool) (reason string, start, end time.Time) {
	current := &s.current
	previous := current.scheduledReset()
	start, end = sample.AsOf, sample.AsOf
	switch {
	case !same && !previous.IsZero() && (!sample.AsOf.Before(previous) || SameReset(sample.AsOf, previous)):
		return scheduledBoundary(sample, previous, next)
	case !same && !first.IsZero() || *sample.Used < *current.Last.Used:
		return "uncertain", start, end
	case first.IsZero() && !next.IsZero():
		// A moving or unreported reset provides no calibration anchor.
		// Preserve an explicit anchor if it can belong to the new schedule.
		maxWindow := time.Duration(sample.Minutes+1) * time.Minute
		if current.Reset != nil && next.Sub(current.Start) <= maxWindow {
			current.First.Reset, current.First.Fixed = sample.Reset, sample.Fixed
			return "", start, end
		}
		return "observed", start, end
	}
	return "", start, end
}

func scheduledBoundary(sample Sample, previous, next time.Time) (reason string, start, end time.Time) {
	end = earlier(sample.AsOf, previous)
	if next.IsZero() {
		return "uncertain", sample.AsOf, end
	}
	start = sample.AsOf
	if SameReset(next, previous.Add(time.Duration(sample.Minutes)*time.Minute)) {
		start = end
	}
	return "scheduled", start, end
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func recovers(following []Sample, dip Sample, scheduled time.Time, used float64) bool {
	for _, sample := range following {
		if sample.AsOf.Sub(dip.AsOf) > dipRecovery || !SameReset(fixedReset(sample), scheduled) {
			return false
		}
		if sample.AsOf.After(dip.AsOf) && *sample.Used >= used {
			return true
		}
	}
	return false
}
