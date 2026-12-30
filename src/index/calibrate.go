package index

import (
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	codexFiveHourMinutes = 300
	weekMinutes          = 7 * 24 * 60
	minCalibrationDelta  = 10
	percentScale         = 100
)

// A 0% opening gauge for a fixed Codex window can follow its first
// request by a few milliseconds. Only extend back to a known schedule.
func prepareSegments(segments []meter.Segment, from time.Time) {
	s := &segments[0]
	a := s.First
	if s.FirstConflict || s.Reason != "observed" || a.Client != "codex" || !a.Fixed || a.Reset.IsZero() || *a.Used != 0 || (a.Minutes != codexFiveHourMinutes && a.Minutes != weekMinutes) {
		return
	}
	start := a.Reset.Add(-time.Duration(a.Minutes) * time.Minute)
	if start.Before(from) {
		start = from
	}
	if start.Before(s.Start) {
		s.Start = start
		s.Reason = "inferred_start"
	}
}

// Ordinary gauges cover (first,last]. A confirmed reset at T routes a
// request at T into the new segment only. Ledger timestamps are milliseconds.
func calibrationRange(segments []meter.Segment, i int) (time.Time, time.Time) {
	s := segments[i]
	if s.Samples == 0 {
		return s.Start, s.Start
	}
	from := time.UnixMilli(s.First.AsOf.UnixMilli() + 1)
	if s.Reset != nil || s.Reason == "inferred_start" || s.Reason == "scheduled" && *s.First.Used == 0 && s.Start.Before(s.First.AsOf) {
		from = s.Start
	}
	to := time.UnixMilli(s.Last.AsOf.UnixMilli() + 1)
	if to.After(s.End) || i+1 < len(segments) && segments[i+1].Reset != nil && segments[i+1].Start.Equal(s.End) {
		to = s.End
	}
	return from, to
}

type poolAccumulator struct {
	continuous  bool
	tokensKnown bool
	usdKnown    bool
	tokens      int64
	nano        int64
}

func (r *Report) poolBudget(segments []meter.Segment, usage *budgetUsage, now time.Time) PoolBudget {
	latest := segments[len(segments)-1].Last
	pool := PoolBudget{
		Client: latest.Client, Profile: latest.Profile, Subscription: latest.Subscription,
		Account: latest.Account, Pool: latest.Pool, Minutes: latest.Minutes, Origin: latest.Origin,
	}
	acc := poolAccumulator{
		continuous:  segments[0].Reset == nil && *segments[0].First.Used == 0 && supportedBudgetScope(latest),
		tokensKnown: true,
		usdKnown:    true,
	}
	for i, s := range segments {
		from, to := calibrationRange(segments, i)
		part := r.calibrate(usage, s, from, to, now)
		pool.Segments = append(pool.Segments, part)
		acc.recordSegment(&pool, s, part, i)
	}
	applyPoolEffectiveTotals(&pool, segments[len(segments)-1], acc)
	return pool
}

func (acc *poolAccumulator) recordSegment(pool *PoolBudget, s meter.Segment, part BudgetSegment, index int) {
	if part.Uncertain || !s.FixedSchedule() || s.Samples == 0 || index > 0 && s.Reset == nil {
		acc.continuous = false
	}
	if part.CapacityTokens == nil {
		acc.tokensKnown = false
	}
	if part.CapacityUSD == nil {
		acc.usdKnown = false
	}
	acc.tokens += part.Calibration.Total
	acc.nano += part.Calibration.Nano
	if !part.Uncertain && part.Samples > 0 {
		pool.Consumed += max(0, *part.Closing-*part.Opening)
	}
	recordSegmentReset(pool, s.Reset)
}

func recordSegmentReset(pool *PoolBudget, reset *meter.Reset) {
	if reset == nil {
		return
	}
	pool.Restored += reset.Before - reset.After
	if reset.After == 0 && (reset.Kind == "paid" || reset.Kind == "manual") {
		pool.Forfeited += percentScale - reset.Before
	}
}

func applyPoolEffectiveTotals(pool *PoolBudget, lastSeg meter.Segment, acc poolAccumulator) {
	last := pool.Segments[len(pool.Segments)-1]
	// A past period may still have a usable closing observation. Preserve
	// its historical estimate without exposing it as a live balance.
	observedEnd := !last.Active && lastSeg.Last.Fresh(last.End.Add(-time.Nanosecond))
	if !acc.continuous || last.Closing == nil || (!observedEnd && (!last.Active || last.Stale)) {
		return
	}
	left := 1 - *last.Closing/percentScale
	if acc.tokensKnown && last.CapacityTokens != nil {
		total := float64(acc.tokens) + *last.CapacityTokens*left
		pool.EffectiveTokens = &total
	}
	if acc.usdKnown && last.CapacityUSD != nil {
		total := float64(acc.nano)/nanoPerUnit + *last.CapacityUSD*left
		pool.EffectiveUSD = &total
	}
	effective := percentScale + pool.Restored
	pool.Effective = &effective
	utilization := pool.Consumed / effective
	pool.Utilization = &utilization
}

func (r *Report) calibrate(usage *budgetUsage, s meter.Segment, from, to, now time.Time) BudgetSegment {
	v := r.initBudgetSegment(usage, s, from, to, now)
	var delta float64
	if s.First.Used != nil && s.Last.Used != nil {
		delta = *s.Last.Used - *s.First.Used
	}
	if status := r.calibrationBlockReason(s, v.Calibration, from, to, delta); status != "" {
		v.Status = status
		return v
	}
	r.applyCalibrationEstimates(&v, s, delta, now)
	return v
}

func (r *Report) initBudgetSegment(usage *budgetUsage, s meter.Segment, from, to, now time.Time) BudgetSegment {
	a, z := s.First, s.Last
	v := BudgetSegment{
		Start: s.Start, End: s.End, First: a.AsOf, Last: z.AsOf, ResetAt: z.Reset,
		Reason: s.Reason, Samples: s.Samples, Dips: s.Dips, Uncertain: s.Uncertain,
		Opening: a.Used, Closing: z.Used, Active: s.Active && r.Filter.Until.Equal(now) && s.Samples > 0,
	}
	if s.FirstConflict {
		v.Opening = nil
	}
	if s.LastConflict {
		v.Closing = nil
		v.ResetAt = time.Time{}
	}
	if s.Samples == 0 {
		v.Closing = nil
	}
	v.Usage = usage.sum(a, s.Start, s.End)
	v.Basis = segmentUsageBasis(v.Usage)
	if from.Before(to) {
		v.Calibration = usage.sum(a, from, to)
	}
	v.Stale = !v.Active || !r.isSegmentLiveFresh(s, now)
	return v
}

func segmentUsageBasis(u Summary) string {
	switch {
	case u.Count == 0:
		return "unknown"
	case u.UnassignedRequests > 0:
		return "includes_scoped_sessions"
	default:
		return "bound"
	}
}

func (r *Report) isSegmentLiveFresh(s meter.Segment, now time.Time) bool {
	z := s.Last
	if s.LastConflict || !z.Fresh(now) {
		return false
	}
	for _, w := range r.Windows {
		if w.Profile == z.Profile && w.Group() == z.Group() && !w.Stale && w.AsOf.Equal(z.AsOf) && w.Origin == z.Origin {
			return true
		}
	}
	return false
}

func (r *Report) calibrationBlockReason(s meter.Segment, c Summary, from, to time.Time, delta float64) string {
	switch {
	case s.Uncertain:
		return "uncertain_boundary"
	case s.Samples == 0:
		return "waiting_for_observation"
	case s.First.Origin == "agy_usage" || s.First.Origin == "claude_history" || s.First.Origin == "claude_statusline" || s.First.Origin == "claude_usage_cache" || s.First.Origin == "claude_sdk":
		return "unverified_scope"
	case !s.FixedSchedule():
		return "unverified_reset"
	case !to.After(from) || delta < minCalibrationDelta:
		return "insufficient_span"
	case c.Count == 0 || c.Total == 0:
		return "no_matched_usage"
	case r.Coverage.Pending > 0 || r.SettingsError || r.ProfilesError:
		return "incomplete_index"
	default:
		return ""
	}
}

func (r *Report) applyCalibrationEstimates(v *BudgetSegment, s meter.Segment, delta float64, now time.Time) {
	c := v.Calibration
	if s.Last.Used == nil || delta <= 0 {
		v.Status = "insufficient_span"
		return
	}
	tokens := float64(c.Total) * percentScale / delta
	v.CapacityTokens = &tokens
	left := 1 - *s.Last.Used/percentScale
	if !v.Stale {
		amount := tokens * left
		v.RemainingTokens = &amount
	}
	if c.Priced != c.Count || c.Estimate == nil {
		v.Status = "partial_prices"
		return
	}
	usd := *c.Estimate * percentScale / delta
	v.CapacityUSD = &usd
	if v.Stale {
		v.Status = "historical_only"
		return
	}
	v.Status = "estimated"
	amount := usd * left
	v.RemainingUSD = &amount
	for _, state := range r.Quota {
		if inv := state.CreditsFor(s.First, now); inv != nil && inv.Available > 0 && !inv.AsOf.Before(s.Start) {
			potential := amount + usd*float64(inv.Available)
			v.PotentialUSD = &potential
		}
	}
}
