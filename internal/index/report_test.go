package index

import (
	"testing"
	"time"
)

func TestSummaryFinishAndFilterClause(t *testing.T) {
	s := Summary{Total: 200, Attributed: 150, Cached: 40, Denominator: 100, Priced: 1, Nano: 500_000_000}
	s.finish()
	if s.Unattributed != 50 || s.Attribution == nil || *s.Attribution != 0.75 || s.CacheHit == nil || *s.CacheHit != 0.4 || s.Estimate == nil || *s.Estimate != 0.5 {
		t.Fatalf("unexpected finished summary: %+v", s)
	}
	from := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	until := from.Add(time.Hour)
	clause, args := (Filter{Account: "acct", Creator: "unknown", From: &from, Until: &until}).clause()
	if len(args) != 4 || clause == "" {
		t.Fatalf("unexpected clause=%q args=%+v", clause, args)
	}
}
