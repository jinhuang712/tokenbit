package index

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// A failed live query must not mask a still-fresh local observation.
// The source and profile are selected before computing any slope.
func (r *Report) unavailable(a meter.Sample, file string) string {
	if reason := r.unavailableProfile(a); reason != "" {
		return reason
	}
	if !strings.HasPrefix(file, "quota:") {
		return ""
	}
	return r.unavailableQuota(a, file)
}

func (r *Report) unavailableProfile(a meter.Sample) string {
	if a.Profile == "" {
		return ""
	}
	for _, src := range r.Sources {
		if src.Client != a.Client || src.Profile != a.Profile || src.Status == "disabled" {
			continue
		}
		if a.Origin == "claude_history" && (src.Failed > 0 || src.Missing > 0 || src.Status == "not_found") {
			return "history_unavailable"
		}
		return ""
	}
	return "profile_inactive"
}

func (r *Report) unavailableQuota(a meter.Sample, file string) string {
	for _, state := range r.Quota {
		if !state.Enabled || "quota:"+state.ID() != file {
			continue
		}
		if state.Code != "ok" && state.Code != "partial_response" {
			return state.Code
		}
		if state.Client != "claude" && a.AsOf.Before(state.LastSuccess) {
			return "window_unreported"
		}
		return ""
	}
	return "refresh_disabled"
}

// Account and subscription are part of Sample.Group. Apply these filters
// once per pool, not once per stored snapshot. Client and profile can differ
// inside the same pool and must still be selected before grouping.
func poolFilter(f seriesQuery) (string, []any) {
	var terms []string
	var args []any
	add := func(field string, v any) {
		terms = append(terms, "json_extract((SELECT CAST(w.sample AS TEXT) FROM windows w WHERE w.scope=windows.scope LIMIT 1),'$."+field+"')=?")
		args = append(args, v)
	}
	if f.Account != "" {
		add("account", f.Account)
	}
	if f.Subscription != "" {
		add("subscription", f.Subscription)
	}
	if f.minutes != 0 {
		add("window_minutes", f.minutes)
	}
	if len(terms) == 0 {
		return "", nil
	}
	return " HAVING " + strings.Join(terms, " AND "), args
}

// Claim once per shared account, pool and reset, before posting to the OS.
func (s *Store) Claim(ctx context.Context, w meter.Window, reason string) (bool, error) {
	var claimed bool
	err := s.withWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM muted WHERE expires<?", time.Now().Add(-24*time.Hour).UnixMilli()); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO muted VALUES(?,?,?)", w.Key, reason, w.Reset.UnixMilli())
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		claimed = n == 1
		return err
	})
	return claimed, err
}

func latestReset(resets []meter.Reset, s meter.Sample, now time.Time) time.Time {
	var last time.Time
	for _, reset := range resets {
		if reset.Matches(s) && reset.At.After(last) && !reset.At.After(now) {
			last = reset.At
		}
	}
	return last
}

func claimKey(a meter.Sample, boundary time.Time) string {
	if boundary.IsZero() {
		return a.Key()
	}
	return meter.Hash(a.Key() + "|" + boundary.UTC().Format(time.RFC3339Nano))
}

// Codex sometimes emits two scheduled times one or two seconds apart.
// Compare the original timestamps rather than quantizing them into buckets.
func isMuted(ctx context.Context, tx *sql.Tx, w *meter.Window, boundary time.Time) error {
	var b strings.Builder
	b.WriteString("SELECT EXISTS(SELECT 1 FROM muted WHERE key IN (?")
	keys := []any{w.Key}
	if w.Client == "codex" && !w.Reset.IsZero() {
		for _, d := range []int{-2, -1, 1, 2} {
			shifted := w.Sample
			shifted.Reset = shifted.Reset.Add(time.Duration(d) * time.Second)
			keys = append(keys, claimKey(shifted, boundary))
			b.WriteString(",?")
		}
	}
	b.WriteString("))")
	return tx.QueryRowContext(ctx, b.String(), keys...).Scan(&w.Muted)
}
