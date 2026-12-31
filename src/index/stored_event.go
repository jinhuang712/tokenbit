package index

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// storedRest is what facts keep of a request in raw: only what the columns
// beside it do not say, which is a third of the whole.
type storedRest struct {
	At          time.Time `json:"at,omitzero"` // where the column is not exact
	Revised     time.Time `json:"revised_at,omitzero"`
	OutputFrom  time.Time `json:"output_from,omitzero"`
	OutputUntil time.Time `json:"output_until,omitzero"`
	OutputMS    int64     `json:"output_ms,omitempty"`
	Line        int64     `json:"line"`
	Basis       string    `json:"basis,omitempty"`
	WriteHour   int64     `json:"cache_write_1h,omitempty"`
	MirrorIDs   []string  `json:"mirror_ids,omitempty"`
	ReportedUSD *float64  `json:"reported_usd,omitempty"`

	NoCache         bool `json:"cache_unknown,omitempty"`
	NoUsage         bool `json:"activity_only,omitempty"`
	ExtraProfile    bool `json:"extra_profile,omitempty"`
	AccountConflict bool `json:"account_conflict,omitempty"`
}

// packEvent makes the raw of a request.
func packEvent(e meter.Event) ([]byte, error) {
	rest := storedRest{
		OutputFrom: e.OutputFrom, OutputUntil: e.OutputUntil, OutputMS: e.OutputMS, Line: e.Line, Basis: e.Basis,
		WriteHour: e.WriteHour, MirrorIDs: e.MirrorIDs, ReportedUSD: e.ReportedUSD,
		NoCache: e.NoCache, NoUsage: e.NoUsage, ExtraProfile: e.ExtraProfile, AccountConflict: e.AccountConflict,
	}
	if !inColumn(e.At) {
		rest.At = e.At
	}
	// The column of a request that was never revised has the time of the request,
	// so that a revision in the same millisecond has to stay here.
	if !inColumn(e.Revised) || e.Revised.UnixMilli() == e.At.UnixMilli() {
		rest.Revised = e.Revised
	}
	return json.Marshal(rest)
}

// inColumn reports that a column, which has milliseconds, says all of a time.
func inColumn(t time.Time) bool {
	return t.Equal(columnTime(t.UnixMilli())) && t.Location() == time.UTC
}

func columnTime(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

// storedEvent reads a request from facts. Its raw is one of packEvent, or a
// whole one from before 0.1.7: what is in it counts, and the columns have the rest.
type storedEvent struct {
	e              meter.Event
	stamp, revised int64
	raw            []byte
}

// storedColumns are the columns that places takes.
const storedColumns = "facts.id,facts.session,facts.stamp,facts.revised,facts.client,facts.provider,facts.connection,facts.request_account,facts.project," +
	"facts.model,facts.version,facts.input,facts.cached,facts.written,facts.output,facts.reasoning,facts.total,facts.mirror,facts.profile,facts.creator,facts.raw"

// storedColumnsOf has them for facts under another name.
func storedColumnsOf(name string) string {
	return strings.ReplaceAll(storedColumns, "facts.", name+".")
}

func (s *storedEvent) places() []any {
	e := &s.e
	return []any{&e.ID, &e.Session, &s.stamp, &s.revised, &e.Client, &e.Provider, &e.Connection, &e.Account, &e.Project,
		&e.Model, &e.Version, &e.Input, &e.Cached, &e.Written, &e.Output, &e.Reasoning, &e.Total, &e.MirrorSession, &e.Profile, &e.Creator, &s.raw}
}

func (s *storedEvent) event() (meter.Event, error) {
	e := s.e
	e.At = columnTime(s.stamp)
	if s.revised != s.stamp {
		e.Revised = columnTime(s.revised)
	}
	err := json.Unmarshal(s.raw, &e)
	return e, err
}
