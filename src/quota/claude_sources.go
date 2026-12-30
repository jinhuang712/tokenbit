package quota

import (
	"cmp"
	"path/filepath"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// readClaudeQuota joins what this computer knows of the quota of Claude Code:
// the cache of Claude Code itself, the claude-super-statusline plugin, and a
// status line that the owner connected. The login is read once for all three.
// The pin is the login of the last result that named one.
func readClaudeQuota(dir string, s Source, projects, pin string, now time.Time) Result {
	login := readClaudeLogin(filepath.Dir(projects))
	result := login.quota(dir, s, projects, pin, now)
	// Also a result without readings tells of a new login.
	result.Subject = login.organization()
	return result
}

func (l claudeLogin) quota(dir string, s Source, projects, pin string, now time.Time) Result {
	relay := l.relay(dir, s, pin, now)
	samples := slices.Concat(claudeSamples(projects, l, s, now), l.samples(s, now))
	// A relay that neither its login nor the owner names stands in only while
	// nothing else is known. Otherwise one login would show as two accounts.
	other := func(a meter.Sample) bool { return len(samples) > 0 && a.Account != samples[0].Account }
	samples = append(samples, slices.DeleteFunc(relay.Samples, other)...)
	switch {
	case len(samples) > 0:
		return Result{Samples: presentClaudeSamples(samples)}
	case relay.Code != errClaudeMissing.Error():
		return relay
	case hasClaudeSamples(projects):
		return Result{Code: errClaudeStale.Error()}
	case l.Usage != nil:
		return Result{Code: errClaudeCache.Error()} // only /usage renews it
	}
	return relay
}

// relay is what a connected status line passed on, unless that was read under
// another login. While the present one cannot be read, the last one that was
// known stands in for it. The relay has the same account as the other sources
// then too.
func (l claudeLogin) relay(dir string, s Source, pin string, now time.Time) Result {
	result, organization := readClaudeRelay(dir, s, now)
	if organization == "" {
		return result
	}
	if present := cmp.Or(l.organization(), pin); present != "" && present != organization {
		return Result{Code: errClaudeStale.Error()}
	}
	for i := range result.Samples {
		result.Samples[i].Account = s.claudeAccount(organization)
	}
	return result
}

// presentClaudeSamples picks one reading for each window, whatever the order
// of the sessions and sources that they are from.
func presentClaudeSamples(readings []meter.Sample) []meter.Sample {
	var out []meter.Sample
	for _, minutes := range [...]int64{300, 10080} {
		window := slices.DeleteFunc(slices.Clone(readings), func(a meter.Sample) bool { return a.Minutes != minutes })
		if len(window) > 0 {
			out = append(out, presentClaudeSample(window))
		}
	}
	return out
}

// presentClaudeSample goes by the newest reading for which window runs, since
// a later reset may be of an earlier login. Of that window the highest counter
// holds, as another session may not have heard of it yet.
func presentClaudeSample(window []meter.Sample) meter.Sample {
	newest := slices.MaxFunc(window, func(a, b meter.Sample) int {
		return cmp.Or(a.AsOf.Compare(b.AsOf), a.Reset.Compare(b.Reset), cmp.Compare(*a.Used, *b.Used), compareClaudeOrigin(a, b))
	})
	if newest.Reset.IsZero() {
		return newest // which no other reading is known to share
	}
	same := slices.DeleteFunc(slices.Clone(window), func(a meter.Sample) bool {
		return a.Reset.IsZero() || !meter.SameWindowReset(a.Reset, newest.Reset)
	})
	return slices.MaxFunc(same, func(a, b meter.Sample) int {
		return cmp.Or(cmp.Compare(*a.Used, *b.Used), a.AsOf.Compare(b.AsOf), compareClaudeOrigin(a, b))
	})
}

// compareClaudeOrigin puts a status line above the cache.
func compareClaudeOrigin(a, b meter.Sample) int {
	rank := func(s meter.Sample) int {
		if s.Origin == "claude_usage_cache" {
			return 0
		}
		return 1
	}
	return cmp.Compare(rank(a), rank(b))
}
