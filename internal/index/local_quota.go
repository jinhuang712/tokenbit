package index

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

// A fresh, account-scoped Codex log is itself a provider observation. Only
// defer automatic polling if it covers the windows we last saw for this
// binding. A manual request still goes through the normal backoff gate.
func (s *Store) localCodex(ctx context.Context, b quota.State, now time.Time) (sampled, until time.Time, err error) {
	resets, err := s.loadCommittedResets(ctx)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	expected, err := s.loadLastRPCWindows(ctx, b, now)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	latest, err := s.loadFreshCodexLogWindows(ctx, b, now)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if !codexLogCoversExpected(expected, latest) {
		return time.Time{}, time.Time{}, nil
	}
	return codexLogDeferUntil(latest, resets, now)
}

func (s *Store) loadCommittedResets(ctx context.Context) ([]meter.Reset, error) {
	var config []byte
	if err := s.db.QueryRowContext(ctx, "SELECT settings FROM observation").Scan(&config); err != nil {
		return nil, err
	}
	var settings struct {
		Resets []meter.Reset `json:"resets"`
	}
	if err := json.Unmarshal(config, &settings); err != nil {
		return nil, err
	}
	return settings.Resets, nil
}

func (s *Store) loadLastRPCWindows(ctx context.Context, b quota.State, now time.Time) ([]meter.Sample, error) {
	if b.LastSuccess.IsZero() || b.LastSuccess.After(now) {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT sample FROM windows WHERE file=? AND stamp=?`,
		"quota:"+b.ID(), b.LastSuccess.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var expected []meter.Sample
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var a meter.Sample
		if err := json.Unmarshal(data, &a); err != nil {
			return nil, err
		}
		if matchesCodexBinding(a, b, now) {
			expected = append(expected, a)
		}
	}
	return expected, rows.Err()
}

func (s *Store) loadFreshCodexLogWindows(ctx context.Context, b quota.State, now time.Time) (map[string]meter.WindowAgreement, error) {
	rows, err := s.db.QueryContext(ctx, `
 SELECT scope,stamp,sample FROM windows
 WHERE stamp>=? AND stamp<=? AND file!='local' AND file NOT GLOB 'quota:*'
 ORDER BY stamp DESC`, now.Add(-meter.WindowTTL).UnixMilli(), now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	matcher := codexLogMatcher{binding: b, now: now}
	latest := map[string]meter.WindowAgreement{}
	for rows.Next() {
		var scope string
		var stamp int64
		var data []byte
		if err := rows.Scan(&scope, &stamp, &data); err != nil {
			return nil, err
		}
		if err := matcher.record(latest, scope, stamp, data); err != nil {
			return nil, err
		}
	}
	return latest, rows.Err()
}

type codexLogMatcher struct {
	binding quota.State
	now     time.Time
}

func (m codexLogMatcher) record(latest map[string]meter.WindowAgreement, scope string, stamp int64, data []byte) error {
	evidence := latest[scope]
	if evidence.First.Used != nil && stamp < evidence.First.AsOf.UnixMilli() {
		return nil
	}
	var a meter.Sample
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	if !matchesCodexLogSample(a, m.binding, m.now) || a.AsOf.Before(evidence.First.AsOf) {
		return nil
	}
	if a.AsOf.After(evidence.First.AsOf) {
		evidence = meter.WindowAgreement{}
	}
	evidence.Add(a)
	latest[scope] = evidence
	return nil
}

func matchesCodexBinding(a meter.Sample, b quota.State, now time.Time) bool {
	return a.Client == "codex" && a.Account == b.Account && a.Profile == b.Profile &&
		a.Subscription == b.Subscription && !a.AsOf.After(now) && a.Valid()
}

func matchesCodexLogSample(a meter.Sample, b quota.State, now time.Time) bool {
	return matchesCodexBinding(a, b, now) && (a.Origin == "" || a.Origin == "codex_log")
}

func codexLogCoversExpected(expected []meter.Sample, latest map[string]meter.WindowAgreement) bool {
	for _, a := range expected {
		log := latest[a.Group()]
		if log.First.Used == nil || log.First.AsOf.Before(a.AsOf) {
			return false
		}
		if log.First.AsOf.Equal(a.AsOf) {
			log.Add(a)
			if log.Conflicted() {
				return false
			}
		}
	}
	return true
}

func codexLogDeferUntil(latest map[string]meter.WindowAgreement, resets []meter.Reset, now time.Time) (sampled, until time.Time, err error) {
	for _, log := range latest {
		expiry, ok := codexLogWindowExpiry(log, resets, now)
		if !ok {
			return time.Time{}, time.Time{}, nil
		}
		if until.IsZero() || expiry.Before(until) {
			until = expiry
		}
		if log.First.AsOf.After(sampled) {
			sampled = log.First.AsOf
		}
	}
	return sampled, until, nil
}

func codexLogWindowExpiry(log meter.WindowAgreement, resets []meter.Reset, now time.Time) (time.Time, bool) {
	a := log.First
	if log.Conflicted() || a.AsOf.Before(latestReset(resets, a, now)) || !a.Fresh(now) || !a.Fixed || a.Reset.IsZero() {
		return time.Time{}, false
	}
	expiry := a.AsOf.Add(meter.WindowTTL)
	if log.EarliestReset.Before(expiry) {
		expiry = log.EarliestReset
	}
	return expiry, expiry.After(now)
}
