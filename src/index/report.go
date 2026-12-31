package index

import (
	"errors"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// Filter selects ledger rows and time bounds for an index query.
type Filter struct {
	Profile      string     `json:"profile,omitempty"`
	Creator      string     `json:"creator,omitempty"`
	AccountBasis string     `json:"account_basis,omitempty"`
	Session      string     `json:"session,omitempty"`
	Client       string     `json:"client,omitempty"`
	Provider     string     `json:"provider,omitempty"`
	Model        string     `json:"model,omitempty"`
	Project      string     `json:"project,omitempty"`
	Subscription string     `json:"subscription,omitempty"`
	Connection   string     `json:"connection,omitempty"`
	Account      string     `json:"account,omitempty"`
	From         *time.Time `json:"from,omitempty"`
	Until        *time.Time `json:"until,omitempty"`
	Group        string     `json:"group_by,omitempty"`
	// Inferred adds to Subscription the requests without billing evidence that
	// their client and connection point to. Account needs evidence and turns it off.
	Inferred bool `json:"include_inferred,omitempty"`
	// Subscriptions picks several at once, sorted and with commas between them,
	// so that filters stay comparable. Only the desktop asks for them, and leaves
	// Subscription empty then.
	Subscriptions string `json:"-"`

	catalog  *meter.Catalog // tells what points to a subscription; nil for the built-in one
	accounts string         // see PickAccount, sorted lines of a subscription and an account
	unnamed  *accountTimes  // of the picked accounts, found by each query
	kept     *keptReadings  // while the economics are worked out
}

func (f Filter) described() meter.Catalog {
	if f.catalog == nil {
		return builtinCatalog
	}
	return *f.catalog
}

// Coverage summarizes file-level gaps, pending scans, and unpaired snapshots.
type Coverage struct {
	Pending  int            `json:"pending_files"`
	Failed   int            `json:"unreadable_files"`
	Missing  int            `json:"missing_files"`
	Partial  int            `json:"unfinished_lines"`
	Gaps     int            `json:"uncertain_records"`
	Unpaired int            `json:"requests_without_snapshot"`
	Reasons  map[string]int `json:"uncertainty_reasons,omitempty"`
	Requests int64          `json:"-"` // of the range, counted when it has gaps
}

// Summary aggregates token counts, attribution coverage, and API-equivalent estimates.
type Summary struct {
	Attributed         int64    `json:"attributed_tokens"`
	Unattributed       int64    `json:"unattributed_tokens"`
	Ambiguous          int64    `json:"ambiguous_tokens"`
	Attribution        *float64 `json:"attribution_coverage"`
	UnassignedRequests int64    `json:"unassigned_account_requests"`
	codex.Tokens
	Count       int64    `json:"observations"`
	Activity    int64    `json:"activity_only"`
	Priced      int64    `json:"priced_observations"`
	Unassigned  int64    `json:"unassigned"`
	Comparable  int64    `json:"cache_comparable"`
	Denominator int64    `json:"comparable_input_tokens"`
	CacheHit    *float64 `json:"cache_read_fraction"`
	Nano        int64    `json:"-"`
	Estimate    *float64 `json:"api_equivalent_usd"`
}

// Group holds aggregated usage totals for a single grouped bucket or session.
type Group struct {
	Profile      string    `json:"profile,omitempty"`
	Creator      string    `json:"creator,omitempty"`
	Key          string    `json:"key"`
	ID           string    `json:"session,omitempty"`
	Client       string    `json:"client"`
	Provider     string    `json:"provider"`
	Account      string    `json:"account,omitempty"`
	Model        string    `json:"model"`
	Subscription string    `json:"subscription"`
	Connection   string    `json:"connection"`
	Project      string    `json:"project"`
	Last         time.Time `json:"last_activity"`
	Summary
}

// Evidence identifies an alternate source record that corroborates a ledger event.
type Evidence struct {
	Profile      string `json:"profile,omitempty"`
	Creator      string `json:"creator,omitempty"`
	Account      string `json:"account,omitempty"`
	AccountBasis string `json:"account_basis,omitempty"`
	File         string `json:"file"`
	Client       string `json:"client"`
	Session      string `json:"session"`
	ID           string `json:"id"`
	Line         int64  `json:"line"`
}

// Detail describes a single ledger event along with its billing attribution and evidence.
type Detail struct {
	RequestAccount string `json:"request_account,omitempty"`
	AccountBasis   string `json:"account_basis"`
	meter.Event
	File         string     `json:"file"`
	Subscription string     `json:"subscription"`
	Kind         string     `json:"billing_kind"`
	Binding      string     `json:"billing_basis"`
	Price        string     `json:"price_basis"`
	Estimate     *float64   `json:"api_equivalent_usd"`
	Evidence     []Evidence `json:"other_evidence,omitempty"`
}

// Route summarizes a distinct observed client, provider, connection, and model combination.
type Route struct {
	Profile        string    `json:"profile"`
	Creator        string    `json:"creator,omitempty"`
	RequestAccount string    `json:"request_account,omitempty"`
	AccountBasis   string    `json:"account_basis"`
	Candidate      string    `json:"candidate_subscription,omitempty"`
	Client         string    `json:"client"`
	Provider       string    `json:"provider"`
	Connection     string    `json:"connection"`
	Account        string    `json:"account,omitempty"`
	Model          string    `json:"model"`
	Version        string    `json:"version,omitempty"`
	Subscription   string    `json:"subscription"`
	Binding        string    `json:"billing_basis"`
	Last           time.Time `json:"last_activity"`
}

// Report is the read-only query snapshot returned for CLI and desktop requests.
type Report struct {
	Models      []ModelRow             `json:"models,omitempty"`
	Economics   *Economics             `json:"economics,omitempty"`
	Expected    *ExpectedValue         `json:"expected_value,omitempty"`
	IdleCycles  map[string]*QuotaCycle `json:"-"`                     // latest completed cycles of windows with no active interval
	Cycle       *QuotaCycle            `json:"quota_cycle,omitempty"` // set when one was asked for, also without an answer
	Ledger      []LedgerEntry          `json:"subscriptions,omitempty"`
	Rejections  []meter.LimitRejection `json:"quota_rejections,omitempty"`
	QuotaError  bool                   `json:"invalid_quota_bindings,omitempty"`
	Quota       []quota.State          `json:"quota_refresh,omitempty"`
	quotaAll    []quota.State          `json:"-"` // also those that the filter leaves out
	Aliases     map[string]string      `json:"account_aliases,omitempty"`
	Accounts    []string               `json:"-"`
	Context     *codex.ContextSample   `json:"session_last_context,omitempty"`
	MetricState string                 `json:"metric_state"`

	Version  int       `json:"schema_version"`
	Revision int64     `json:"revision"`
	Checked  time.Time `json:"checked_at"`
	Stale    bool      `json:"stale"`
	Filter   Filter    `json:"filter"`
	Found    []Found   `json:"found_subscriptions,omitzero"` // none is an answer too
	Status
	Coverage Coverage        `json:"coverage"`
	Totals   Summary         `json:"totals"`
	CacheHit *float64        `json:"cache_read_fraction"`
	Sessions []Group         `json:"sessions,omitempty"`
	Groups   []Group         `json:"groups,omitempty"`
	Events   []Detail        `json:"events,omitempty"`
	Routes   []Route         `json:"routes,omitempty"`
	Bindings []meter.Binding `json:"bindings,omitempty"`
	Windows  []meter.Window  `json:"windows,omitempty"`
	// What the adapters tell of quotas that are no windows, and what they offer.
	Observations []ObservationView `json:"observations,omitempty"`
	QuotaOffers  []QuotaOfferView  `json:"quota_offers,omitempty"`
	Weekly       *Weekly           `json:"weekly,omitempty"`
	Paid         *float64          `json:"subscription_paid_usd"`
	Extra        *float64          `json:"extra_paid_usd"`
	Payments     []meter.Payment   `json:"payments,omitempty"`
	Limits       *codex.Limits     `json:"session_last_reported_limits,omitempty"`
	LastGap      string            `json:"last_gap,omitempty"`
	LastGapLine  int64             `json:"last_gap_line,omitempty"`
	Omitted      map[string]int    `json:"omitted,omitempty"`
	Hints        []string          `json:"hints,omitempty"`
	Days         []Group           `json:"-"` // of the whole history, by quarter hour and client
	Hourly       bool              `json:"-"` // the charts of the range show its hours, not its days
	Usage        []Group           `json:"-"` // of the range of the charts, by quarter hour and client
	ModelDays    []Group           `json:"-"` // of the range of the charts, by quarter hour and model
	SpeedDays    []SpeedDay        `json:"-"` // of the range of the charts, by their hours or days
	Settings     meter.Preferences `json:"-"` // as of the last scan
	Catalog      meter.Catalog     `json:"-"` // of all clients and subscriptions, for the desktop

	hinted  []extHint         `json:"-"` // the subscriptions that adapters saw signs of
	divided bool              `json:"-"` // the estimate also tells who used the period when
	exts    extView           `json:"-"` // what the registry says of the adapters
	looks   []extDiscoveryRow `json:"-"` // what those found that there still are
}

// ErrSession reports that a requested session identifier was not found in the index.
var ErrSession = errors.New("session_not_found")

// ErrFilter reports invalid query flags or filter combinations.
var ErrFilter = errors.New("invalid_arguments")

// Groups lists the supported --group-by dimensions for usage and activity queries.
var Groups = []string{"profile", "creator", "account_basis", "session", "client", "provider", "model", "project", "subscription", "connection", "account", "kind", "day", "hour", "price", "binding"}

// Request specifies the command, filters, and reference clock for Store.Query.
type Request struct {
	BillingCycle    int // how many billing cycles back, 0 the current one
	GoPlan, GoModel string
	BillingPeriod   bool // take the range from the billing day
	// CycleGroup is the Group of a quota window. One of its cycles then sets the
	// range, the subscription and the account of an overview, of models or of
	// usage, whatever else is asked for.
	CycleGroup string
	CycleBack  int // 0 the current cycle, 1 the last completed one that was observed
	Filter
	Command string
	Limit   int    // rows of each list; 0 keeps them all
	Sort    string // one of Sorts
	Speeds  bool   // the desktop's model page asks for timings only on its speed view
	Desktop bool
	// TodayChart is for the desktop alone: the reader picked today, or another
	// range with a name that goes on to now. On its first day the charts go back
	// into yesterday, and the figures do not.
	TodayChart bool
	Now        time.Time
}

func (f Filter) clause() (string, []any) {
	var args []any
	var b strings.Builder
	b.WriteString(" WHERE 1=1")
	add := func(expr string, v any) {
		b.WriteString(" AND ")
		b.WriteString(expr)
		b.WriteByte('?')
		args = append(args, v)
	}
	for _, field := range []struct{ k, v string }{
		{"profile", f.Profile}, {"account_basis", f.AccountBasis}, {"session", f.Session},
		{"client", f.Client}, {"provider", f.Provider}, {"model", f.Model},
		{"project", f.Project}, {"connection", f.Connection}, {"account", f.Account},
	} {
		if field.v != "" {
			add(field.k+"=", field.v)
		}
	}
	if expr, more := f.subscriptionClause(); expr != "" {
		b.WriteString(" AND ")
		b.WriteString(expr)
		args = append(args, more...)
	}
	if f.Creator != "" {
		add("coalesce(nullif(creator,''),'unknown')=", f.Creator)
	}
	if f.From != nil {
		add("stamp>=", f.From.UnixMilli())
	}
	if f.Until != nil {
		add("stamp<", f.Until.UnixMilli())
	}
	return b.String(), args
}

func (s *Summary) finish() {
	s.Unattributed = s.Total - s.Attributed
	if s.Total > 0 {
		v := float64(s.Attributed) / float64(s.Total)
		s.Attribution = &v
	}
	if s.Denominator > 0 {
		n := float64(s.Cached) / float64(s.Denominator)
		s.CacheHit = &n
	}
	if s.Priced > 0 {
		amount := float64(s.Nano) / nanoPerUnit
		s.Estimate = &amount
	}
}

func (s *Summary) add(u Summary) {
	s.Input += u.Input
	s.Output += u.Output
	s.Cached += u.Cached
	s.Written += u.Written
	s.Reasoning += u.Reasoning
	s.Total += u.Total
	s.Count += u.Count
	s.Activity += u.Activity
	s.Comparable += u.Comparable
	s.Denominator += u.Denominator
	s.Priced += u.Priced
	s.Unassigned += u.Unassigned
	s.Attributed += u.Attributed
	s.Ambiguous += u.Ambiguous
	s.UnassignedRequests += u.UnassignedRequests
	s.Nano += u.Nano
}
