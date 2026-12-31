package index

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// A failed live query must not mask a still-fresh local observation.
// The source and profile are selected before computing any slope.
func (r *Report) unavailable(a meter.Sample, file string, now time.Time) string {
	if reason := cmp.Or(r.unavailableAdapter(a), r.unavailableProfile(a)); reason != "" {
		return reason
	}
	if !strings.HasPrefix(file, "quota:") {
		return ""
	}
	return r.unavailableQuota(a, file, now)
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
	if readBy(a) != "" && !r.turnedOff(a.Client) {
		return ""
	}
	return codeInactive
}

// turnedOff reports a client whose sources are off. An adapter also reads quotas of
// a profile that is no source here: with the login of a built-in tool, or of one
// that has no usage.
func (r *Report) turnedOff(client string) bool {
	return slices.ContainsFunc(r.Sources, func(src Source) bool { return src.Client == client && src.Status == extDisabled })
}

// unavailableAdapter says why nobody stands behind what an adapter once read. It
// may have used the profile of a built-in tool, which goes on without it.
func (r *Report) unavailableAdapter(a meter.Sample) string {
	id := readBy(a)
	if id == "" {
		return ""
	}
	if code := r.exts.blocks(id); quota.Revokes(code) && code != quota.AdapterCannot {
		return code
	}
	return ""
}

// readBy names the adapter that a reading comes from, or nothing. The owner can
// give a plan any name, and also one like those of an adapter.
func readBy(a meter.Sample) string {
	if !strings.HasPrefix(a.Origin, "adapter") {
		return ""
	}
	id, _, _ := meter.ParseExtID(a.Subscription)
	return id
}

func (r *Report) unavailableQuota(a meter.Sample, file string, now time.Time) string {
	state, known := r.quotaOf(file)
	switch {
	case !known:
		return "refresh_disabled"
	case !state.Enabled:
		return stoppedReason(state)
	case state.Asks("claude"):
		return unavailableClaude(a, state.Code, now)
	case !quotaAnswered(state.Code):
		return state.Code
	case state.Adapter == "" && a.AsOf.Before(state.LastSuccess): // one answer of an adapter can hold readings of several times
		return "window_unreported"
	}
	return ""
}

// quotaOf finds the binding that a reading came through. It may read another
// account than the one it is named after, so a filter that leaves out the
// binding can still select its readings.
func (r *Report) quotaOf(file string) (quota.State, bool) {
	states := r.quotaAll
	if states == nil {
		states = r.Quota
	}
	i := slices.IndexFunc(states, func(state quota.State) bool { return quotaFile(state.Source) == file })
	if i < 0 {
		return quota.State{}, false
	}
	return states[i], true
}

func quotaAnswered(code string) bool { return code == "ok" || code == "partial_response" }

// unavailableClaude lets a fresh reading stand while Claude Code has nothing
// newer to tell.
func unavailableClaude(a meter.Sample, code string, now time.Time) string {
	if quotaAnswered(code) || (code == "relay_stale" || code == "claude_cache_stale") && a.Fresh(now) {
		return ""
	}
	return code
}

// stoppedReason tells a check that another login has ended from one that its owner
// turned off.
func stoppedReason(state quota.State) string {
	if state.Code == codeChanged {
		return codeChanged
	}
	return "refresh_disabled"
}

// eachScope lists the scopes of the readings as "scopes". It goes from one to the
// next through the index, as there are thousands of readings for each.
const eachScope = `WITH RECURSIVE scopes(scope) AS (SELECT min(scope) FROM windows
 UNION ALL SELECT (SELECT min(w.scope) FROM windows w WHERE w.scope>scopes.scope) FROM scopes WHERE scopes.scope IS NOT NULL)
`

// Account and subscription are part of Sample.Group. Apply these filters
// once per pool, not once per stored snapshot. Client and profile can differ
// inside the same pool and must still be selected before grouping.
// The conditions go into a query that starts with eachScope.
func poolFilter(f seriesQuery) (string, []any) {
	var terms []string
	var args []any
	of := func(field string) string {
		return "json_extract((SELECT CAST(w.sample AS TEXT) FROM windows w WHERE w.scope=scopes.scope LIMIT 1),'$." + field + "')"
	}
	add := func(field string, v any) {
		terms = append(terms, of(field)+"=?")
		args = append(args, v)
	}
	if f.Account != "" {
		add("account", f.Account)
	}
	if f.hasSubscriptionFilter() {
		only, picked := anyOf(of("subscription"), f.subscriptionList())
		terms, args = append(terms, only), append(args, picked...)
	}
	if f.minutes != 0 {
		add("window_minutes", f.minutes)
	}
	if len(terms) == 0 {
		return "", nil
	}
	return " AND " + strings.Join(terms, " AND "), args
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
