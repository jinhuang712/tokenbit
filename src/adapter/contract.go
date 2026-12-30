package adapter

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// The contract that every adapter answers to, those of this package as well as
// those that run outside of it. An adapter describes what it reads, finds what
// is there, and reads usage and quotas. It never writes to the index, and what
// it returns names no path, no key and no address.

// Discoverer tells what an adapter can read, and finds what of it is there.
type Discoverer interface {
	// Descriptor names the clients, providers and subscriptions of the adapter.
	// It is the same on every computer.
	Descriptor() meter.Catalog
	Discover(ctx context.Context) (DiscoveryResult, error)
}

// UsageReader reads the requests of one profile, from where it stopped before.
type UsageReader interface {
	ReadUsage(ctx context.Context, req UsageRequest) (UsageResult, error)
}

// QuotaReader asks for one quota, and only after its owner allowed that.
type QuotaReader interface {
	ReadQuota(ctx context.Context, req QuotaRequest) (QuotaResult, error)
}

// ProfileDiscovery is a set of logs or a login of a client, under a name that
// stays the same.
type ProfileDiscovery struct {
	Client  string `json:"client"`
	Profile string `json:"profile"`
	Name    string `json:"name,omitempty"` // for people
}

// ConnectionDiscovery is a connection that a client is set up to use. It says
// nothing about which requests went through it.
type ConnectionDiscovery struct {
	Client     string `json:"client"`
	Profile    string `json:"profile,omitempty"`
	Connection string `json:"connection"`
	Provider   string `json:"provider,omitempty"`
	Model      string `json:"model,omitempty"`
}

// SubscriptionHint is a sign of a subscription. It is no proof that anybody
// pays for it, and never decides a bill.
type SubscriptionHint struct {
	Subscription string    `json:"subscription"`
	Client       string    `json:"client"`
	Profile      string    `json:"profile,omitempty"`
	Connection   string    `json:"connection,omitempty"`
	Account      string    `json:"account,omitempty"` // hashed
	Last         time.Time `json:"last_sign,omitzero"`
}

// QuotaOffer is a quota that could be asked for. Offering it asks nobody.
type QuotaOffer struct {
	Subscription string `json:"subscription"`
	Client       string `json:"client"`
	Profile      string `json:"profile"`
	Account      string `json:"account"` // hashed, or a stand-in for the login of now
}

// DiscoveryResult is what an adapter found on this computer.
type DiscoveryResult struct {
	Profiles    []ProfileDiscovery    `json:"profiles,omitempty"`
	Connections []ConnectionDiscovery `json:"connections,omitempty"`
	Hints       []SubscriptionHint    `json:"subscription_hints,omitempty"`
	Offers      []QuotaOffer          `json:"quota_offers,omitempty"`
	WatchPaths  []string              `json:"-"` // where a change calls for another look; never written down
}

// How much one result can hold. An adapter with more events gives them in
// several results.
const (
	MaxResultEvents       = 10_000
	MaxResultObservations = 1_000
	MaxResultRejections   = 1_000
	MaxResultGaps         = 65    // reasons, one of which is for the sanitizer
	MaxGapCount           = 1e9   // of one reason
	MaxDiscovered         = 1_000 // of each kind
	MaxRetryAfter         = 7 * 24 * time.Hour
)

// ErrResult reports a result that breaks this contract. Nothing of it counts.
var ErrResult = errors.New("invalid_result")

// ErrSnapshot reports a result that belongs to another snapshot than those
// before it.
var ErrSnapshot = errors.New("snapshot_changed")

// reasonKey is how a gap or a status is named, for the index and the interface.
var reasonKey = regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")

// checkAll finds the first of a list that is not valid, or a list that is too
// long. It never repeats what the adapter wrote.
func checkAll[T any](what string, list []T, most int, valid func(T) bool) error {
	if len(list) > most {
		return fmt.Errorf("%w: more than %d %s", ErrResult, most, what)
	}
	if i := slices.IndexFunc(list, func(one T) bool { return !valid(one) }); i >= 0 {
		return fmt.Errorf("%w: %s %d", ErrResult, what, i)
	}
	return nil
}

// label reports a name that is there and can be kept, and maybe one that need
// not be there.
func label(s string) bool { return meter.Label(s) != "" }
func maybe(s string) bool { return meter.Label(s) == s }

func (p ProfileDiscovery) valid() bool {
	return meter.ValidClient(p.Client) && label(p.Profile) && (p.Name == "" || meter.ValidName(p.Name))
}

func (c ConnectionDiscovery) valid() bool {
	return meter.ValidClient(c.Client) && label(c.Connection) && maybe(c.Profile) && maybe(c.Provider) && maybe(c.Model)
}

func (h SubscriptionHint) valid() bool {
	return meter.ValidSubscription(h.Subscription) && meter.ValidClient(h.Client) && maybe(h.Profile) && maybe(h.Connection) &&
		(h.Account == "" || meter.ValidAccount(h.Account)) && meter.Storable(h.Last)
}

func (o QuotaOffer) valid() bool {
	return meter.ValidSubscription(o.Subscription) && meter.ValidClient(o.Client) && label(o.Profile) && meter.ValidAccount(o.Account)
}

// Validate checks that everything found has a name that can be kept.
func (r DiscoveryResult) Validate() error {
	return cmp.Or(
		checkAll("profiles", r.Profiles, MaxDiscovered, ProfileDiscovery.valid),
		checkAll("connections", r.Connections, MaxDiscovered, ConnectionDiscovery.valid),
		checkAll("subscription hints", r.Hints, MaxDiscovered, SubscriptionHint.valid),
		checkAll("quota offers", r.Offers, MaxDiscovered, QuotaOffer.valid),
	)
}

// MaxCursorToken bounds what an adapter can have the index remember for it.
const MaxCursorToken = 4096

// ErrCursor reports a place that cannot be kept.
var ErrCursor = errors.New("invalid_cursor")

// Cursor is the place in a source up to which its usage has been read. The
// zero value is its beginning. An adapter uses whichever fields fit its source.
type Cursor struct {
	Offset int64     `json:"offset,omitempty"`
	Stamp  time.Time `json:"stamp,omitzero"`
	Token  string    `json:"token,omitempty"`
}

// Validate checks that the index can keep the place.
func (c Cursor) Validate() error {
	if c.Offset < 0 || len(c.Token) > MaxCursorToken || !meter.Storable(c.Stamp) ||
		!utf8.ValidString(c.Token) || strings.ContainsFunc(c.Token, unicode.IsControl) {
		return ErrCursor
	}
	return nil
}

// The ways in which a UsageResult relates to what was read before.
const (
	ModeIncremental = "incremental" // it adds to that
	ModeSnapshot    = "snapshot"    // it takes the place of all that
)

// UsageRequest asks for the usage of a profile after a place in it. SnapshotID
// is that of the results before, where a snapshot goes on.
type UsageRequest struct {
	Client     string `json:"client"`
	Profile    string `json:"profile"`
	Cursor     Cursor `json:"cursor,omitzero"`
	SnapshotID string `json:"snapshot_id,omitempty"`
}

// UsageResult is what was read. Gaps count by reason what was there and could
// not be told. Until it is Complete there is more to read after NextCursor, and
// a snapshot must not yet take the place of anything. A snapshot in several
// results names itself in SnapshotID, the same in each of them: what comes under
// another name belongs to another snapshot, and cannot go on with this one.
type UsageResult struct {
	Mode         string                 `json:"mode"`
	SnapshotID   string                 `json:"snapshot_id,omitempty"`
	Events       []meter.Event          `json:"events,omitempty"`
	Rejections   []meter.LimitRejection `json:"rejections,omitempty"`
	Observations []meter.Observation    `json:"observations,omitempty"`
	Gaps         map[string]int         `json:"gaps,omitempty"`
	NextCursor   Cursor                 `json:"next_cursor,omitzero"`
	Complete     bool                   `json:"complete"`
}

// Validate checks the form of the result and its size. The index judges the
// events themselves when it takes them.
func (r UsageResult) Validate() error {
	switch {
	case r.Mode != ModeIncremental && r.Mode != ModeSnapshot:
		return fmt.Errorf("%w: mode", ErrResult)
	case !maybe(r.SnapshotID) || r.SnapshotID != "" && r.Mode != ModeSnapshot || r.Mode == ModeSnapshot && !r.Complete && r.SnapshotID == "":
		return fmt.Errorf("%w: snapshot", ErrResult)
	case len(r.Events) > MaxResultEvents:
		return fmt.Errorf("%w: more than %d events", ErrResult, MaxResultEvents)
	case len(r.Gaps) > MaxResultGaps:
		return fmt.Errorf("%w: more than %d gaps", ErrResult, MaxResultGaps)
	}
	for reason, n := range r.Gaps {
		if !reasonKey.MatchString(reason) || n <= 0 || n > MaxGapCount {
			return fmt.Errorf("%w: gaps", ErrResult)
		}
	}
	if err := r.NextCursor.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrResult, err)
	}
	return cmp.Or(
		checkAll("rejections", r.Rejections, MaxResultRejections, validRejection),
		checkAll("observations", r.Observations, MaxResultObservations, meter.Observation.Valid),
	)
}

func validRejection(v meter.LimitRejection) bool {
	return meter.ValidClient(v.Client) && maybe(v.Origin) && maybe(v.Profile) && maybe(v.Session) && maybe(v.Account) && maybe(v.Period) &&
		!v.AsOf.IsZero() && meter.Storable(v.AsOf, v.Reset)
}

// QuotaRequest asks for the quota that was offered.
type QuotaRequest struct {
	QuotaOffer
}

// QuotaResult is the answer. Subject is a fingerprint of the login that was
// asked, so that a change of it is noticed. Code says why there is no reading,
// and RetryAfter how long to wait before asking again.
type QuotaResult struct {
	Subject      string              `json:"subject,omitempty"`
	Observations []meter.Observation `json:"observations,omitempty"`
	Code         string              `json:"status,omitempty"`
	RetryAfter   time.Duration       `json:"retry_after_ns,omitempty"`
}

// Validate checks the form of the answer and every reading in it.
func (r QuotaResult) Validate() error {
	switch {
	case !maybe(r.Subject):
		return fmt.Errorf("%w: subject", ErrResult)
	case r.Code != "" && !reasonKey.MatchString(r.Code):
		return fmt.Errorf("%w: status", ErrResult)
	case r.RetryAfter < 0 || r.RetryAfter > MaxRetryAfter:
		return fmt.Errorf("%w: retry", ErrResult)
	}
	return checkAll("observations", r.Observations, MaxResultObservations, meter.Observation.Valid)
}
