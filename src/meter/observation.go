package meter

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ObservationKind is the form in which a service tells what is left.
type ObservationKind string

// Observation kinds supported across built-in and external adapters.
const (
	ObservationWindow    ObservationKind = "window"    // a share of a span of time, as in a Sample
	ObservationBalance   ObservationKind = "balance"   // money that was paid in and is used up
	ObservationBudget    ObservationKind = "budget"    // money that may be spent, of which some is
	ObservationInventory ObservationKind = "inventory" // things to use one by one, such as earned resets
)

// Observation is one reading of a quota, whichever adapter took it. Each kind
// has figures of its own, and a reading with those of another kind is invalid.
type Observation struct {
	Kind         ObservationKind `json:"kind"`
	Origin       string          `json:"origin,omitempty"`
	Adapter      string          `json:"adapter,omitempty"` // empty for what Tokenbit reads by itself
	Client       string          `json:"client"`
	Profile      string          `json:"profile,omitempty"`
	Account      string          `json:"account"` // a stand-in where the service names none
	Subscription string          `json:"subscription"`
	Pool         string          `json:"pool"`
	Label        string          `json:"label,omitempty"` // of the pool, for people
	AsOf         time.Time       `json:"as_of"`
	Reset        time.Time       `json:"resets_at,omitzero"`

	// Of a window. A budget can have the length of its span too.
	Period      string   `json:"period,omitempty"`
	Minutes     int64    `json:"window_minutes,omitempty"`
	UsedPercent *float64 `json:"used_percent,omitempty"`
	FixedReset  bool     `json:"fixed_reset,omitempty"`

	// Of a balance (what remains, perhaps of a total) and of a budget (what was
	// used of a limit), in units of the currency, which can be one that only the
	// service has, such as CREDITS. More than the limit can be used.
	Currency    string   `json:"currency,omitempty"`
	Remaining   *float64 `json:"remaining,omitempty"`
	TotalAmount *float64 `json:"total_amount,omitempty"`
	UsedAmount  *float64 `json:"used_amount,omitempty"`
	LimitAmount *float64 `json:"limit_amount,omitempty"`

	// Of an inventory.
	Available *int        `json:"available,omitempty"`
	ResetType string      `json:"reset_type,omitempty"`
	Expiries  []time.Time `json:"expiries,omitempty"`
}

const (
	maxWindowMinutes = 525600 // a year
	maxExpiries      = 256
	wholePercent     = 100

	// maxAmount is the most money that a reading may hold, as with the tokens of a
	// request. More is a mistake, and could not be counted with.
	maxAmount = 1e12
)

var currency = regexp.MustCompile("^[A-Z]{3,12}$")

// builtInOrigins say how Tokenbit itself came to a reading, now or in an earlier
// version. The index trusts some of them more than others, so that no adapter
// may claim one.
var builtInOrigins = []string{
	"codex_log", "codex_rpc", "claude_log", "claude_history", "claude_statusline", "claude_usage_cache", "claude_sdk",
	"agy_cli", "agy_usage", "go_usage", "opencode_api", "local_import",
}

// Valid reports a reading that can be kept.
func (o Observation) Valid() bool {
	if !o.validScope() || !o.validTimes() {
		return false
	}
	switch o.Kind {
	case ObservationWindow:
		return !o.hasMoney() && !o.hasInventory() && o.sample().Valid()
	case ObservationBalance:
		return o.validMoney() && !o.hasWindow() && o.Minutes == 0 && !o.hasInventory() &&
			o.Remaining != nil && o.UsedAmount == nil && o.LimitAmount == nil &&
			(o.TotalAmount == nil || *o.TotalAmount >= *o.Remaining)
	case ObservationBudget:
		return o.validMoney() && !o.hasWindow() && o.Minutes >= 0 && o.Minutes <= maxWindowMinutes && !o.hasInventory() &&
			o.UsedAmount != nil && o.LimitAmount != nil && *o.LimitAmount > 0 && o.Remaining == nil && o.TotalAmount == nil
	case ObservationInventory:
		return !o.hasMoney() && !o.hasWindow() && o.Minutes == 0 &&
			o.Available != nil && Label(o.ResetType) != "" && len(o.Expiries) <= min(*o.Available, maxExpiries)
	}
	return false
}

// validScope checks whose quota it is.
func (o Observation) validScope() bool {
	return o.validSource() && ValidClient(o.Client) && ValidSubscription(o.Subscription) && ValidAccount(o.Account) && Label(o.Pool) != "" &&
		Label(o.Origin) == o.Origin && Label(o.Profile) == o.Profile && Label(o.Period) == o.Period &&
		(o.Label == "" || ValidName(o.Label))
}

// validSource checks that an adapter speaks for itself. It may read a quota with
// the login of a built-in client, but the quota is always of a subscription of
// its own, and it says so.
func (o Observation) validSource() bool {
	if !ownedBy(o.Adapter, o.Client) {
		return false
	}
	if o.Adapter == "" {
		return ownedBy("", o.Subscription)
	}
	return ownID(o.Adapter, o.Subscription) && !slices.Contains(builtInOrigins, o.Origin)
}

func (o Observation) validTimes() bool {
	if o.AsOf.IsZero() || !o.Reset.IsZero() && !o.Reset.After(o.AsOf) || slices.ContainsFunc(o.Expiries, time.Time.IsZero) {
		return false
	}
	return Storable(append([]time.Time{o.AsOf, o.Reset}, o.Expiries...)...)
}

func (o Observation) validMoney() bool {
	for _, amount := range []*float64{o.Remaining, o.TotalAmount, o.UsedAmount, o.LimitAmount} {
		if amount != nil && !(*amount >= 0 && *amount <= maxAmount) { // NaN is neither
			return false
		}
	}
	return currency.MatchString(o.Currency)
}

func (o Observation) hasWindow() bool { return o.UsedPercent != nil || o.FixedReset }

func (o Observation) hasMoney() bool {
	return o.Currency != "" || o.Remaining != nil || o.TotalAmount != nil || o.UsedAmount != nil || o.LimitAmount != nil
}

func (o Observation) hasInventory() bool {
	return o.Available != nil || o.ResetType != "" || len(o.Expiries) > 0
}

// Group is the same for all readings of one quota that were taken in one way, and
// never the same for two adapters, nor for one and Tokenbit itself. That of a valid
// window is the group of its sample. Any other kind also keeps the clients, the
// profiles and the origins apart, so that no reading is lost to one that somebody
// may not be able to use.
func (o Observation) Group() string {
	scope := []string{string(o.Kind), o.Adapter, o.Client, o.Profile, o.Origin, o.Subscription, o.Account, o.Pool}
	switch o.Kind {
	case ObservationWindow:
		return o.sample().groupOf(o.Adapter)
	case ObservationInventory:
		scope = append(scope, o.ResetType)
	default:
		scope = append(scope, o.Currency, strconv.FormatInt(o.Minutes, 10))
	}
	return Hash(strings.Join(scope, "|"))
}

// Key is the same for all readings up to one reset.
func (o Observation) Key() string {
	return Hash(o.Group() + "|" + o.Reset.UTC().Format(time.RFC3339Nano))
}

// Fresh reports a reading that still says something about now. Once something
// of an inventory has expired, its count is no longer known.
func (o Observation) Fresh(now time.Time) bool {
	ended := func(t time.Time) bool { return !t.After(now) }
	return o.Valid() && !o.AsOf.After(now) && now.Sub(o.AsOf) <= WindowTTL &&
		(o.Reset.IsZero() || !ended(o.Reset)) && !slices.ContainsFunc(o.Expiries, ended)
}

// UsedShare is how much is used of a window or of a budget, in percent. More than
// a hundred of a budget can be, and no other kind has a limit. It is nil where the
// share is no number, which JSON could not write.
func (o Observation) UsedShare() *float64 {
	if o.Kind != ObservationBudget || o.UsedAmount == nil || o.LimitAmount == nil || !(*o.LimitAmount > 0) {
		return cloned(o.UsedPercent)
	}
	share := *o.UsedAmount / *o.LimitAmount * wholePercent
	if math.IsInf(share, 0) || math.IsNaN(share) {
		return nil
	}
	return &share
}

// ToSample gives a valid window as the index keeps it. No other kind is one.
func (o Observation) ToSample() (Sample, bool) {
	if o.Kind != ObservationWindow || !o.Valid() {
		return Sample{}, false
	}
	return o.sample(), true
}

func (o Observation) sample() Sample {
	return Sample{
		Period: o.Period, Origin: o.Origin, Profile: o.Profile, Client: o.Client, Subscription: o.Subscription, Account: o.Account,
		Pool: o.Pool, AsOf: o.AsOf, Reset: o.Reset, Minutes: o.Minutes, Used: cloned(o.UsedPercent), Fixed: o.FixedReset,
	}
}

// FromSample is the window that a sample was taken of.
func FromSample(s Sample) Observation {
	adapter, _, ok := ParseExtID(s.Client)
	if !ok {
		adapter, _, _ = ParseExtID(s.Subscription)
	}
	return Observation{
		Kind: ObservationWindow, Adapter: adapter,
		Period: s.Period, Origin: s.Origin, Profile: s.Profile, Client: s.Client, Subscription: s.Subscription, Account: s.Account,
		Pool: s.Pool, AsOf: s.AsOf, Reset: s.Reset, Minutes: s.Minutes, UsedPercent: cloned(s.Used), FixedReset: s.Fixed,
	}
}

func cloned(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Storable reports times that JSON can write, in the zone they came with as well
// as in UTC. It knows only years of four digits and zones less than a day away.
// One time that ran wild would otherwise fail the write of the whole index.
func Storable(times ...time.Time) bool { return !slices.ContainsFunc(times, wild) }

func wild(t time.Time) bool {
	const day = 24 * 60 * 60
	_, zone := t.Zone()
	first, last := min(t.Year(), t.UTC().Year()), max(t.Year(), t.UTC().Year())
	return first < 1 || last > 9999 || zone <= -day || zone >= day
}
