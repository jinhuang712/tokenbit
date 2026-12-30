package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"
)

// How reading a source ended is kept with the source, in figures and names alone.

const (
	maxExtUsed    = 64  // connections of one source
	maxExtDropped = 1e9 // as far as they are counted
)

// extDiagnostics says what a source gave, in figures and names alone.
type extDiagnostics struct {
	Name       string         `json:"name,omitempty"`
	Events     int            `json:"last_events"`
	Gaps       map[string]int `json:"gaps,omitempty"`
	HandedGaps map[string]int `json:"handed_gaps,omitempty"`
	Handed     bool           `json:"handed_over,omitempty"`    // nobody but whoever hands usage over speaks of it
	Dropped    int            `json:"dropped_events,omitempty"` // handed over while it was off
	Used       []Use          `json:"used,omitempty"`
}

// extOutcome is how reading a source ended.
type extOutcome struct {
	source  extSource
	name    string
	status  string
	code    string // of the failure, or empty
	events  int
	gaps    map[string]int
	used    uses
	beside  bool // it was handed over, and says nothing about the reading itself
	dropped int  // events that were handed over and are not taken
}

func (s *Store) saveOutcome(ctx context.Context, o extOutcome) error {
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		if err := saveOutcomeTx(ctx, tx, o); err != nil {
			return err
		}
		return bumpRevision(ctx, tx)
	})
}

// saveOutcomeTx keeps how reading a source ended. A failure leaves the time of
// the last success.
func saveOutcomeTx(ctx context.Context, tx *sql.Tx, o extOutcome) error {
	var last int64
	var before, status, code string
	err := tx.QueryRowContext(ctx, "SELECT last_sync,diagnostics,status,last_error FROM ext_sources WHERE adapter=? AND client=? AND profile=?",
		o.source.adapter, o.source.client, o.source.profile).Scan(&last, &before, &status, &code)
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return err
	}
	d := decodeDiagnostics(before)
	d.Handed = o.beside && (isNew || d.Handed)
	if o.beside && !d.Handed {
		o.status, o.code = status, code // how reading it goes is not for this to say
	}
	if o.code == "" && o.dropped == 0 {
		last = time.Now().UnixMilli()
	}
	d.note(o)
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ext_sources VALUES(?,?,?,?,?,?,?)",
		o.source.adapter, o.source.client, o.source.profile, o.status, last, o.code, string(data))
	return err
}

// note takes the figures of an outcome. What is handed over and what is read
// are two streams, each with gaps of its own.
func (d *extDiagnostics) note(o extOutcome) {
	d.Name = cmp.Or(o.name, d.Name)
	d.Used = mergeUsed(d.Used, o.used)
	switch {
	case o.dropped > 0:
		d.Dropped = min(d.Dropped+o.dropped, maxExtDropped)
	case o.beside:
		d.Events, d.HandedGaps = o.events, o.gaps
	case o.code == "":
		d.Events, d.Gaps = o.events, o.gaps
	}
}

// allGaps adds up what is missing of a source.
func (d extDiagnostics) allGaps() map[string]int {
	out := maps.Clone(d.Gaps)
	for reason, n := range d.HandedGaps {
		if out == nil {
			out = map[string]int{}
		}
		out[reason] += n
	}
	return out
}

// decodeDiagnostics reads a row. A broken one only costs what it says.
func decodeDiagnostics(data string) extDiagnostics {
	var d extDiagnostics
	if json.Unmarshal([]byte(data), &d) != nil {
		return extDiagnostics{}
	}
	return d
}

// mergeUsed keeps when each connection was last at work, of those that were at
// work lately.
func mergeUsed(before []Use, now uses) []Use {
	all := uses{}
	maps.Copy(all, now)
	for _, v := range before {
		all.note(v.Client, v.Connection, v.Last)
	}
	list := all.list()
	slices.SortStableFunc(list, func(a, b Use) int { return b.Last.Compare(a.Last) })
	return list[:min(len(list), maxExtUsed)]
}
