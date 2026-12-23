package main

import (
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/index"
)

func TestIncompleteMarkOnlyForWhatMovesTheFigures(t *testing.T) {
	now := overviewNow
	scan := func(last time.Time) []index.Source {
		return []index.Source{{Client: "claude", Pending: 12, LastSuccess: last}}
	}
	for _, c := range []struct {
		name string
		r    index.Report
		want []string
	}{
		{name: "deleted logs", r: index.Report{Coverage: index.Coverage{Missing: 183, Partial: 1}}},
		{name: "routine check", r: index.Report{Coverage: index.Coverage{Pending: 12}, Sources: scan(now.Add(-20 * time.Second))}},
		{name: "catching up", r: index.Report{Coverage: index.Coverage{Pending: 12}, Sources: scan(now.Add(-time.Hour))}, want: []string{"正在补录 12 份日志"}},
		{name: "first scan", r: index.Report{Coverage: index.Coverage{Pending: 12}, Sources: scan(time.Time{})}, want: []string{"正在补录 12 份日志"}},
		{name: "unreadable log", r: index.Report{Coverage: index.Coverage{Failed: 2}}, want: []string{"2 份日志读不出来"}},
		{name: "marked by the plus sign", r: index.Report{Coverage: index.Coverage{Gaps: 30, Reasons: map[string]int{"antigravity_cache_unknown": 30}, Requests: 100}}},
		{name: "a few of many", r: index.Report{Coverage: index.Coverage{Gaps: 3, Requests: 3000}}},
		{name: "enough to be off", r: index.Report{Coverage: index.Coverage{Gaps: 3, Requests: 100}}, want: []string{"3 次请求的用量不确定"}},
	} {
		if got := coverageGaps(c.r, now); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
