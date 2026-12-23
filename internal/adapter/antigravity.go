package adapter

import (
	"context"
	"database/sql"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

type agRecord struct {
	event meter.Event
	keys  [3]string
	root  int
}

type agRecords struct {
	seen    map[string]int
	records []agRecord
}

func (rs *agRecords) lookup(key string) (int, bool) {
	position, ok := rs.seen[key]
	if !ok {
		return 0, false
	}
	root := position
	for root != rs.records[root].root {
		root = rs.records[root].root
	}
	for position != root {
		next := rs.records[position].root
		rs.records[position].root = root
		position = next
	}
	return root, true
}

func (rs *agRecords) add(event meter.Event, attempt agAttempt, fallback string) {
	// Alternate identifiers on the same metadata record link aliases for one
	// response. They also identify retry mirrors without comparing counts.
	keys := attempt.keys
	position := rs.resolveKeys(keys)
	if position == -1 {
		position = rs.resolveFallback(keys, fallback)
	}
	if position == -1 {
		if fallback == "" && keys == ([3]string{}) {
			return
		}
		position = len(rs.records)
		event.ID = fallback
		rs.records = append(rs.records, agRecord{event: event, root: position})
	}
	rs.records[position].merge(event, keys)
	rs.indexAliases(position, keys, fallback)
}

func (rs *agRecords) resolveKeys(keys [3]string) int {
	position := -1
	for _, key := range keys {
		if key == "" {
			continue
		}
		found, ok := rs.lookup(key)
		if !ok {
			continue
		}
		if position == -1 {
			position = found
			continue
		}
		if position != found {
			// One record can connect two previously separate aliases.
			first, second := min(position, found), max(position, found)
			other := &rs.records[second]
			rs.records[first].merge(other.event, other.keys)
			other.root = first
			position = first
		}
	}
	return position
}

func (rs *agRecords) resolveFallback(keys [3]string, fallback string) int {
	if fallback == "" {
		return -1
	}
	found, ok := rs.lookup(fallback)
	if !ok {
		return -1
	}
	other := rs.records[found].keys
	if keys == ([3]string{}) || other == ([3]string{}) {
		return found
	}
	return -1
}

func (rs *agRecords) indexAliases(position int, keys [3]string, fallback string) {
	for _, key := range keys {
		if key != "" {
			rs.seen[key] = position
		}
	}
	if _, ok := rs.seen[fallback]; fallback != "" && !ok {
		rs.seen[fallback] = position
	}
}

func (rec *agRecord) merge(event meter.Event, keys [3]string) {
	useDirectTime := strings.HasSuffix(rec.event.Basis, "_linked_step") && !strings.HasSuffix(event.Basis, "_linked_step")
	if !event.At.IsZero() && (rec.event.At.IsZero() || useDirectTime) {
		rec.event.At = event.At
		rec.event.Line = event.Line
		rec.event.Basis = event.Basis
	}
	if rec.event.Model == "" {
		rec.event.Model = event.Model
	}
	if rec.event.Provider == "" {
		rec.event.Provider = event.Provider
		rec.event.Connection = event.Connection
	}
	if rec.event.OutputMS == 0 {
		rec.event.OutputMS = event.OutputMS
	}
	if rec.event.NoCache && !event.NoCache {
		rec.event.Tokens, rec.event.NoCache = event.Tokens, false
	}
	for rank, key := range keys {
		if key != "" && rec.keys[rank] == "" {
			rec.keys[rank] = key
		}
	}
	for _, key := range rec.keys {
		if key != "" {
			rec.event.ID = key
			break
		}
	}
}

func antigravityDatabase(ctx context.Context, db *sql.DB, client, path string) (meter.Batch, error) {
	var batch meter.Batch
	rows, err := loadAGRows(ctx, db, &batch)
	if err != nil {
		return batch, err
	}
	// The generated metadata often carries the canonical model label while
	// the matching step supplies the actual occurrence timestamp.
	models, stepTimes := indexAGRows(rows)
	session := meter.Hash(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	builder := agBuilder{
		batch:     &batch,
		client:    client,
		session:   session,
		models:    models,
		stepTimes: stepTimes,
		records:   agRecords{seen: make(map[string]int)},
	}
	builder.collect(rows)
	emitAGBatch(&batch, builder.records)
	return batch, nil
}

func loadAGRows(ctx context.Context, db *sql.DB, batch *meter.Batch) ([]agRow, error) {
	var rows []agRow
	recognized := false
	for _, table := range []struct{ name, column string }{{"steps", "metadata"}, {"gen_metadata", "data"}} {
		cols, err := dbColumns(ctx, db, table.name)
		if err != nil {
			return nil, err
		}
		if len(cols) == 0 {
			continue
		}
		if !dbHasCols(cols, "idx", table.column) {
			return nil, errDBSchema
		}
		recognized = true
		more, err := readAGTable(ctx, db, batch, table.name, table.column)
		if err != nil {
			return nil, err
		}
		rows = append(rows, more...)
	}
	if !recognized {
		return nil, errDBSchema
	}
	return rows, nil
}

func indexAGRows(rows []agRow) (map[uint64]string, map[int64]time.Time) {
	models := make(map[uint64]string)
	stepTimes := make(map[int64]time.Time)
	for _, row := range rows {
		if !row.generation && !row.at.IsZero() {
			stepTimes[row.index] = row.at
		}
		if row.modelID != 0 && row.model != "" {
			previous := models[row.modelID]
			if previous == "" || strings.HasPrefix(previous, "model_placeholder") {
				models[row.modelID] = row.model
			}
		}
	}
	return models, stepTimes
}

type agBuilder struct {
	batch     *meter.Batch
	client    string
	session   string
	models    map[uint64]string
	stepTimes map[int64]time.Time
	records   agRecords
}

func (b *agBuilder) collect(rows []agRow) {
	for _, row := range rows {
		event, fallback, timestampBasis := agRowContext(row, b.client, b.session, b.stepTimes)
		b.addPrimary(event, row, fallback, timestampBasis)
		b.addRetries(event, row, timestampBasis)
	}
}

func agRowContext(row agRow, client, session string, stepTimes map[int64]time.Time) (meter.Event, string, string) {
	stepKey := "antigravity:step:" + session + ":"
	genKey := "antigravity:generation:" + session + ":"
	event := meter.Event{Session: session, Client: client, At: row.at, Line: row.index, Basis: "antigravity_step", Project: "unknown"}
	fallback := stepKey + strconv.FormatInt(row.index, 10)
	timestampBasis := ""
	if !row.generation {
		return event, fallback, timestampBasis
	}
	event.Basis = "antigravity_generation"
	fallback = genKey + strconv.FormatInt(row.index, 10)
	if len(row.steps) == 1 {
		fallback = stepKey + strconv.FormatInt(row.steps[0], 10)
	}
	if event.At.IsZero() {
		event.At = agLinkedStepTime(row.steps, stepTimes)
		if !event.At.IsZero() {
			timestampBasis = "_linked_step"
		}
	}
	return event, fallback, timestampBasis
}

func (b *agBuilder) addPrimary(event meter.Event, row agRow, fallback, timestampBasis string) {
	if !row.primary.hasUsage {
		return
	}
	if row.generation && len(row.steps) > 1 && row.primary.keys == ([3]string{}) {
		b.batch.Gap("antigravity_unidentified_generation")
		return
	}
	event.Basis += timestampBasis
	event.OutputMS = row.outputMS
	b.records.add(agEvent(event, row, row.primary, b.models), row.primary, fallback)
}

func (b *agBuilder) addRetries(event meter.Event, row agRow, timestampBasis string) {
	for _, retry := range row.retries {
		if retry.keys == ([3]string{}) {
			b.batch.Gap("antigravity_unidentified_retry")
			continue
		}
		retryEvent := event
		retryEvent.Basis += "_retry" + timestampBasis
		b.records.add(agEvent(retryEvent, row, retry, b.models), retry, "")
	}
}

func emitAGBatch(batch *meter.Batch, records agRecords) {
	for position, rec := range records.records {
		if position != rec.root {
			continue
		}
		event := rec.event
		if event.At.IsZero() {
			batch.Gap("antigravity_missing_timestamp")
			continue
		}
		if event.NoCache {
			batch.Gap("antigravity_cache_unknown")
		}
		batch.Events = append(batch.Events, event)
	}
}

func agLinkedStepTime(indices []int64, stepTimes map[int64]time.Time) time.Time {
	var found time.Time
	for _, index := range indices {
		at := stepTimes[index]
		if at.IsZero() || (!found.IsZero() && !found.Equal(at)) {
			return time.Time{}
		}
		found = at
	}
	return found
}

func readAGTable(ctx context.Context, db *sql.DB, batch *meter.Batch, table, column string) ([]agRow, error) {
	rows, err := db.QueryContext(ctx, "SELECT idx, "+column+" FROM "+table+" ORDER BY idx")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	decode := agReadStepRow
	if table == "gen_metadata" {
		decode = agReadGenerationRow
	}
	var result []agRow
	for rows.Next() {
		var idx int64
		var blob []byte
		if err := rows.Scan(&idx, &blob); err != nil {
			return nil, err
		}
		row, err := decode(idx, blob)
		if err != nil {
			batch.Gap("antigravity_invalid_metadata")
			continue
		}
		if agRowUseful(row) {
			result = append(result, row)
		}
	}
	return result, rows.Err()
}

func agRowUseful(row agRow) bool {
	return row.primary.hasUsage || len(row.retries) != 0 || row.model != "" || (!row.generation && !row.at.IsZero())
}

func agEvent(event meter.Event, row agRow, usage agAttempt, models map[uint64]string) meter.Event {
	event.Tokens, event.NoCache = usage.tokens, usage.noCache
	modelID := usage.modelID
	if modelID == 0 {
		modelID = row.modelID
	}
	event.Model = models[modelID]
	if event.Model == "" && modelID == row.modelID {
		event.Model = row.model
	}
	if event.Model == "" && modelID != 0 {
		event.Model = "antigravity-model-" + strconv.FormatUint(modelID, 10)
	}
	providerID := usage.providerID
	if providerID == 0 {
		providerID = row.providerID
	}
	switch providerID {
	case 3:
		event.Provider, event.Connection = "google", "vertex-ai"
	case 24:
		event.Provider, event.Connection = "google", "gemini-api"
	case 30:
		event.Provider, event.Connection = "google", "google-evergreen"
	default:
		if providerID != 0 {
			event.Connection = "antigravity-provider-" + strconv.FormatUint(providerID, 10)
		}
	}
	return event
}
