package index

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
)

// RouteKey identifies a model sold over a specific connection. For a
// model-only report the other dimensions are deliberately empty.
type RouteKey struct {
	Model      string `json:"model"`
	Provider   string `json:"provider,omitempty"`
	Client     string `json:"client,omitempty"`
	Connection string `json:"connection,omitempty"`
}

type ModelRow struct {
	RouteKey
	Summary
	Share        *float64      `json:"token_share"`
	Average      float64       `json:"tokens_per_request"`
	UnitUSD      *float64      `json:"api_usd_per_million_output_tokens"`
	PriceStatus  string        `json:"price_status"`
	TimingStatus string        `json:"timing_status"`
	Codex        *VisibleSpeed `json:"codex_visible"`
	OpenCode     *MessageSpeed `json:"opencode_message"`
	Writing      *WritingSpeed `json:"writing_speed"`
}

type Percentiles struct {
	P10 float64 `json:"p10"`
	P50 float64 `json:"p50"`
	P90 float64 `json:"p90"`
}
type Speed struct {
	Samples int     `json:"samples"`
	Tokens  int64   `json:"tokens"`
	Millis  int64   `json:"duration_ms"`
	TPS     float64 `json:"tokens_per_second"`
	Percentiles
}
type VisibleSpeed struct {
	Messages   int    `json:"messages_observed"`
	All        *Speed `json:"all"`
	Final      *Speed `json:"final_answer"`
	Commentary *Speed `json:"commentary"`
}
type MessageSpeed struct {
	Messages   int          `json:"messages_observed"`
	Elapsed    *Speed       `json:"end_to_end"`
	AfterFirst *Speed       `json:"first_token_to_completion"`
	TTFT       *Percentiles `json:"time_to_first_token_ms"`
}

type rates struct {
	tokens, ms int64
	samples    []float64
}

func (a *rates) add(tokens, ms int64) {
	if tokens <= 0 || ms <= 0 {
		return
	}
	a.tokens += tokens
	a.ms += ms
	a.samples = append(a.samples, 1000*float64(tokens)/float64(ms))
}
func percentiles(v []float64) *Percentiles {
	if len(v) == 0 {
		return nil
	}
	slices.Sort(v)
	at := func(q float64) float64 {
		pos := float64(len(v)-1) * q
		i := int(pos)
		return v[i] + (v[min(i+1, len(v)-1)]-v[i])*(pos-float64(i))
	}
	return &Percentiles{P10: at(.1), P50: at(.5), P90: at(.9)}
}
func (a *rates) result() *Speed {
	p := percentiles(a.samples)
	if p == nil {
		return nil
	}
	return &Speed{Samples: len(a.samples), Tokens: a.tokens, Millis: a.ms, TPS: 1000 * float64(a.tokens) / float64(a.ms), Percentiles: *p}
}

type modelStats struct {
	row                                 ModelRow
	visible, open                       int
	all, final, comment, elapsed, after rates
	ttft                                []float64
}

func (a *modelStats) finish(total int64, hasTimingIndex bool) ModelRow {
	m := a.row
	m.finish()
	if total > 0 {
		v := float64(m.Total) / float64(total)
		m.Share = &v
	}
	m.Average = float64(m.Total) / float64(m.Count)
	switch {
	case m.Priced == 0:
		m.PriceStatus = "unpriced"
	case m.Priced != m.Count:
		m.PriceStatus = "partial_prices"
	case m.Output == 0:
		m.PriceStatus = "no_output"
	default:
		m.PriceStatus = "complete"
		unit := *m.Estimate * 1e6 / float64(m.Output)
		m.UnitUSD = &unit
	}
	if a.visible > 0 {
		m.Codex = &VisibleSpeed{Messages: a.visible, All: a.all.result(), Final: a.final.result(), Commentary: a.comment.result()}
	}
	if a.open > 0 {
		m.OpenCode = &MessageSpeed{Messages: a.open, Elapsed: a.elapsed.result(), AfterFirst: a.after.result(), TTFT: percentiles(a.ttft)}
	}
	n := len(a.all.samples) + len(a.elapsed.samples)
	switch {
	case !hasTimingIndex:
		m.TimingStatus = "index_upgrade_required"
	case a.visible+a.open == 0:
		m.TimingStatus = "no_timing_evidence"
	case n == 0:
		m.TimingStatus = "missing_or_invalid_timing"
	case n < a.visible+a.open:
		m.TimingStatus = "partial_timing"
	default:
		m.TimingStatus = "observed"
	}
	return m
}

type modelBuckets map[RouteKey]*modelStats

func (b modelBuckets) find(k RouteKey, f Filter) *modelStats {
	if f.Group == "model" {
		k = RouteKey{Model: k.Model}
	}
	return b[k]
}

// The ledger is the only source of totals. Timing samples are attached
// afterwards so a multi-message response can never multiply a charge.
func (r *Report) modelMetrics(ctx context.Context, tx *sql.Tx, q Request) error {
	f := r.Filter
	groups, total, err := groupedContext(ctx, tx, f)
	if err != nil {
		return err
	}
	r.Totals = total
	buckets := initModelBuckets(groups, f.Group)
	if len(buckets) == 0 {
		return nil
	}
	ready := true
	if !q.Desktop {
		if ready, err = buckets.loadTimings(ctx, tx, f); err != nil {
			return err
		}
	}
	for _, row := range buckets {
		r.Models = append(r.Models, row.finish(total.Total, ready))
	}
	slices.SortFunc(r.Models, func(a, b ModelRow) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.Model, b.Model), cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Client, b.Client), cmp.Compare(a.Connection, b.Connection))
	})
	return nil
}

func initModelBuckets(groups []Group, group string) modelBuckets {
	buckets := modelBuckets{}
	for _, g := range groups {
		if g.Count == 0 {
			continue
		}
		key := RouteKey{Model: g.Key}
		if group == "route" {
			key = RouteKey{Model: g.Model, Client: g.Client, Provider: g.Provider, Connection: g.Connection}
		}
		buckets[key] = &modelStats{row: ModelRow{RouteKey: key, Summary: g.Summary}}
	}
	return buckets
}

func (b modelBuckets) loadTimings(ctx context.Context, tx *sql.Tx, f Filter) (bool, error) {
	// Opening a v3 index in read-only mode must not run migrations.
	var ready bool
	if err := tx.QueryRowContext(ctx, "SELECT count(*)=2 FROM sqlite_schema WHERE type='table' AND name IN ('request_times','message_times')").Scan(&ready); err != nil || !ready {
		return false, err
	}
	if f.Client == "" || f.Client == "codex" {
		if err := b.visibleSpeeds(ctx, tx, f); err != nil {
			return false, err
		}
	}
	if f.Client == "" || f.Client == "opencode" {
		if err := b.openCodeSpeeds(ctx, tx, f); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (a *modelStats) recordOpenCode(output int64, elapsed, first sql.NullInt64) {
	a.open++
	if !elapsed.Valid || elapsed.Int64 <= 0 {
		return
	}
	a.elapsed.add(output, elapsed.Int64)
	if first.Valid && first.Int64 >= 0 && first.Int64 < elapsed.Int64 {
		a.after.add(output, elapsed.Int64-first.Int64)
		a.ttft = append(a.ttft, float64(first.Int64))
	}
}

func (b modelBuckets) openCodeSpeeds(ctx context.Context, tx *sql.Tx, f Filter) error {
	clause, args := f.clause()
	var q strings.Builder
	q.WriteString(`SELECT l.model,l.provider,l.client,l.connection,l.output,t.elapsed,t.first_ms FROM (SELECT * FROM ledger`)
	q.WriteString(clause)
	q.WriteString(` AND measured AND client='opencode' AND output>0 AND connection!='claude-agent') l LEFT JOIN request_times t ON t.file=l.file AND t.id=l.id`)
	rows, err := tx.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k RouteKey
		var output int64
		var elapsed, first sql.NullInt64
		if err := rows.Scan(&k.Model, &k.Provider, &k.Client, &k.Connection, &output, &elapsed, &first); err != nil {
			return err
		}
		if a := b.find(k, f); a != nil {
			a.recordOpenCode(output, elapsed, first)
		}
	}
	return rows.Err()
}

func visibleSpeedsQuery(f Filter) (string, []any) {
	// Messages lack a response ID. Require one consistent model and route
	// across the turn, and never let an account filter hide conflicting evidence.
	// Collapse replayed message IDs before computing percentiles.
	scope := f
	scope.From, scope.Until = nil, nil
	clause, args := scope.clause()
	match := strings.TrimPrefix(clause, " WHERE ")
	var q strings.Builder
	q.WriteString(`WITH messages AS MATERIALIZED (
    SELECT item,turn,model,phase,tokens,elapsed FROM message_times
    WHERE item IN (SELECT item FROM message_times WHERE stamp>=? AND stamp<?)
    GROUP BY item
    HAVING max(conflict)=0 AND min(stamp)=max(stamp) AND min(turn)=max(turn)
    AND min(model)=max(model) AND min(phase)=max(phase) AND min(tokens)=max(tokens) AND min(elapsed)=max(elapsed)
 ), turns AS (
    SELECT t.turn,l.model,l.provider,l.client,l.connection
    FROM request_times t JOIN (
       SELECT file,id,model,provider,client,connection,stamp,(`)
	q.WriteString(match)
	q.WriteString(`) AS selected FROM ledger
       WHERE client='codex' AND measured
    ) l ON l.id=t.id AND l.file=t.file
    WHERE t.turn!='' AND t.turn IN (SELECT turn FROM messages)
    GROUP BY t.turn
    HAVING min(l.selected)=1 AND min(l.model)=max(l.model) AND min(l.provider)=max(l.provider)
       AND min(NOT EXISTS (
          SELECT 1 FROM facts copy JOIN request_times alt ON alt.file=copy.file AND alt.id=copy.id
          WHERE copy.id=t.id AND copy.file<>t.file AND alt.turn<>t.turn
       ))=1
       AND min(l.connection)=max(l.connection) AND max(l.stamp>=? AND l.stamp<?)=1
 )
 SELECT t.model,t.provider,t.client,t.connection,m.phase,m.tokens,m.elapsed
 FROM messages m JOIN turns t ON t.turn=m.turn AND m.model=t.model`)
	params := append([]any{f.From.UnixMilli(), f.Until.UnixMilli()}, args...)
	params = append(params, f.From.UnixMilli(), f.Until.UnixMilli())
	return q.String(), params
}

func (b modelBuckets) visibleSpeeds(ctx context.Context, tx *sql.Tx, f Filter) error {
	query, params := visibleSpeedsQuery(f)
	rows, err := tx.QueryContext(ctx, query, params...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k RouteKey
		var phase string
		var tokens, ms int64
		if err := rows.Scan(&k.Model, &k.Provider, &k.Client, &k.Connection, &phase, &tokens, &ms); err != nil {
			return err
		}
		if a := b.find(k, f); a != nil {
			a.recordVisible(phase, tokens, ms)
		}
	}
	return rows.Err()
}

func (a *modelStats) recordVisible(phase string, tokens, ms int64) {
	a.visible++
	a.all.add(tokens, ms)
	switch phase {
	case "final_answer":
		a.final.add(tokens, ms)
	case "commentary":
		a.comment.add(tokens, ms)
	}
}
