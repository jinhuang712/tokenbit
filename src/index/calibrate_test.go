package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func TestSortPoolBudgetsOrdersByMinutesWithoutOverflow(t *testing.T) {
	now := instant
	a := PoolBudget{Account: "acct", Subscription: "chatgpt", Pool: "codex", Minutes: 300, Segments: []BudgetSegment{{Last: now}}}
	b := PoolBudget{Account: "acct", Subscription: "chatgpt", Pool: "codex", Minutes: 10080, Segments: []BudgetSegment{{Last: now}}}
	pools := []PoolBudget{a, b}
	sortPoolBudgets(pools)
	if pools[0].Minutes != 10080 || pools[1].Minutes != 300 {
		t.Fatalf("expected weekly pool before 5h pool, got %+v", pools)
	}
}

func TestPrepareSegmentsExtendsCodexZeroOpeningGauge(t *testing.T) {
	from := instant
	reset := from.Add(5 * time.Hour)
	zero := 0.0
	sample := meter.Sample{
		Client: "codex", Subscription: "chatgpt", Account: "acct", Pool: "codex",
		Minutes: 300, Fixed: true, AsOf: from.Add(2 * time.Minute), Reset: reset, Used: &zero,
	}
	segments := []meter.Segment{{Start: sample.AsOf, End: reset, First: sample, Last: sample, Reason: "observed", Samples: 1}}
	prepareSegments(segments, from)
	if segments[0].Reason != "inferred_start" || !segments[0].Start.Equal(from) {
		t.Fatalf("expected inferred_start at %v, got %+v", from, segments[0])
	}
}

func TestUnverifiedClaudeReadingsAreNotCalibrated(t *testing.T) {
	for _, origin := range []string{"claude_statusline", "claude_usage_cache", "claude_sdk", "claude_history"} {
		s := meter.Segment{Samples: 2, First: meter.Sample{Origin: origin}}
		if got := (&Report{}).calibrationBlockReason(s, Summary{}, instant, instant.Add(time.Hour), 50); got != "unverified_scope" {
			t.Errorf("%s: %q", origin, got)
		}
	}
}
