package quota

import (
	"context"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// State is the public, committed refresh status. LastSuccess refers to the
// actual observation even when the same status line is replayed many times.
type State struct {
	Source
	Enabled     bool       `json:"enabled"`
	Code        string     `json:"status"`
	LocalAsOf   time.Time  `json:"local_as_of,omitzero"`
	LastAttempt time.Time  `json:"last_attempt,omitzero"`
	LastSuccess time.Time  `json:"last_success,omitzero"`
	Next        time.Time  `json:"next_refresh,omitzero"`
	RetryAt     time.Time  `json:"retry_at,omitzero"`
	Failures    int        `json:"consecutive_failures,omitempty"`
	Inventory   *Inventory `json:"reset_inventory,omitempty"`
}

// adapterOrigin begins the origin of every reading that an adapter was asked for.
const adapterOrigin = "adapter:"

func (s Source) Origin() string {
	if s.Adapter != "" {
		return adapterOrigin + s.Adapter
	}
	switch s.Client {
	case "codex":
		return "codex_rpc"
	case "opencode":
		return "go_usage"
	case "antigravity-cli":
		return "agy_usage"
	case "claude":
		return "claude_statusline"
	}
	return ""
}

func (s Source) Valid() bool {
	if s.Adapter != "" {
		return s.validForAdapter()
	}
	if !meter.ValidAccount(s.Account) || meter.Label(s.Profile) == "" || s.Client != "opencode" && s.KeyEnv != "" {
		return false
	}
	switch s.Client {
	case "codex":
		return s.Subscription == "chatgpt" && len(s.Account) == 24
	case "claude":
		return s.Subscription == "claude"
	case "opencode":
		if s.Account == OpenCodeLogin || s.Account == OpenCodeActive {
			return s.UsesOpenCodeLogin()
		}
		return s.Subscription == "opencode-go" && ValidKeyEnv(s.KeyEnv)
	case "antigravity-cli":
		return s.Subscription == "google-ai-ultra" && s.Account == CurrentAgy
	}
	return false
}

// validForAdapter checks that an adapter is asked for a subscription of its own.
// It may use the login of any client for that.
func (s Source) validForAdapter() bool {
	owner, _, ok := meter.ParseExtID(s.Subscription)
	return ok && owner == s.Adapter && meter.ValidExtSegment(s.Adapter) && meter.ValidClient(s.Client) &&
		meter.Label(s.Profile) != "" && meter.ValidAccount(s.Account) && s.KeyEnv == ""
}

// One live binding per client profile and one query per shared account. Go
// allows several explicitly named keys. Aliases never grant permission. What an
// adapter is asked for only stands in the way of the very same query.
func (s Source) Conflicts(b Source) bool {
	if s.Adapter != "" || b.Adapter != "" {
		return s == b
	}
	if s.Subscription != b.Subscription {
		return false
	}
	if s.Account == b.Account {
		return true
	}
	if s.Client == "opencode" {
		return s.KeyEnv == b.KeyEnv
	}
	return s.Profile == b.Profile
}

func (s Source) Read(ctx context.Context, dir, profilePath, pin string) Result {
	switch s.Client {
	case "codex":
		return Codex(ctx, s, profilePath)
	case "antigravity-cli":
		return Antigravity(ctx, s)
	case "opencode":
		return OpenCode(ctx, s, profilePath, pin)
	case "claude":
		return readClaudeWithSDK(ctx, s, claudeReadTarget{dir: dir, projects: profilePath, pin: pin, now: time.Now().UTC()})
	}
	return Result{Code: "unsupported_source"}
}

const (
	manualRefreshCooldown = 15 * time.Second
	defaultRefreshDelay   = 4 * time.Minute
	nearLimitRefreshDelay = time.Minute
	nearResetLead         = 5 * time.Minute
	resetGraceDelay       = 2 * time.Second
	claudeRelayInterval   = 30 * time.Second
	initialFailureBackoff = 30 * time.Second
	maxFailureBackoff     = 15 * time.Minute
	missingLoginRetry     = time.Minute
	nearLimitPercent      = 90
)

// ownerMends are the failures that end when the owner signs in, or lets
// another login be asked.
var ownerMends = []string{
	"auth_unavailable", "unauthorized", "identity_unavailable", "account_mismatch", "account_changed", "client_missing",
	"go_login_missing", "go_active_unavailable", "missing_key", "invalid_key", "credential_changed", "duplicate_credential",
}

// OwnerMends reports a failure that says nothing against asking again as soon
// as the owner turns the check off and on.
func (s State) OwnerMends() bool { return slices.Contains(ownerMends, s.Code) }

// The ways in which the consent of the owner to ask an adapter ends. Nothing but
// another press on the switch brings it back.
const (
	AdapterDisabled = "adapter_disabled"
	AdapterRemoved  = "adapter_removed"
	AdapterChanged  = "digest_mismatch"
	AdapterCannot   = "unsupported_operation"
)

// AdapterReplaced says why a check did not go on: the owner turned it on for an
// adapter that is another one now.
const AdapterReplaced = "adapter_replaced"

// Stopped reports a check of an adapter that waits for another press on its
// switch, since whoever is asked, or signed in, is not whom the owner agreed to.
func (s State) Stopped() bool {
	return s.Adapter != "" && !s.Enabled && (s.Code == "account_changed" || s.Code == AdapterReplaced)
}

// Revokes reports a code that ends the grant of its source.
func Revokes(code string) bool {
	return code == AdapterDisabled || code == AdapterRemoved || code == AdapterChanged || code == AdapterCannot
}

// loginMissing reports that OpenCode has no key yet, which is seen without
// asking anybody.
func (s State) loginMissing() bool {
	return s.Code == "go_login_missing" || s.Code == "go_active_unavailable"
}

func (s State) Due(now time.Time, manual bool) bool {
	return s.Enabled && !now.Before(s.RetryAt) && (!now.Before(s.Next) || manual && !now.Before(s.manualGate()))
}

// manualGate is when the owner may ask again. Local-only Claude readings cost
// nothing to check, while active CLI queries share the standard cooldown.
func (s State) manualGate() time.Time {
	if s.Asks("claude") && (s.Code == "" || claudeLocalCode(s.Code) || s.Code == "ok" && !s.Next.IsZero() && s.Next.Sub(s.LastAttempt) <= claudeRelayInterval) {
		return time.Time{}
	}
	return s.LastAttempt.Add(manualRefreshCooldown)
}

func claudeLocalCode(code string) bool {
	switch code {
	case errClaudeMissing.Error(), errClaudeStale.Error(), errClaudeCache.Error(), errClaudeInvalid.Error(), errClaudeSource.Error():
		return true
	}
	return false
}

func claudeLocalSamples(samples []meter.Sample) bool {
	return len(samples) > 0 && !slices.ContainsFunc(samples, func(s meter.Sample) bool { return s.Origin == claudeSDKOrigin })
}

// NextDue returns the earliest time after now when this enabled binding will
// become automatically eligible to run, honoring both Next and RetryAt.
func (s State) NextDue(now time.Time) time.Time {
	return s.nextGate(now, s.Next)
}

// NextManualDue returns the earliest time after now when a manual refresh can
// dispatch for this enabled binding, honoring RetryAt and any manual cooldown.
func (s State) NextManualDue(now time.Time) time.Time {
	gate := s.Next
	cooldown := s.manualGate()
	if gate.IsZero() || cooldown.Before(gate) {
		gate = cooldown
	}
	return s.nextGate(now, gate)
}

func (s State) nextGate(now, gate time.Time) time.Time {
	if !s.Enabled {
		return time.Time{}
	}
	if s.RetryAt.After(gate) {
		gate = s.RetryAt
	}
	if !gate.After(now) {
		return now
	}
	return gate
}

func (s *State) Record(now time.Time, r Result) {
	s.LocalAsOf = time.Time{}
	s.Inventory = r.Inventory
	s.LastAttempt = now
	s.Code = r.Code
	s.RetryAt = time.Time{}
	var delay time.Duration
	if len(r.Samples)+len(r.Observations) == 0 {
		delay = s.recordFailure(now, r.RetryAfter)
	} else {
		delay = s.recordSuccess(now, r)
	}
	if s.Asks("claude") && (claudeLocalSamples(r.Samples) || len(r.Samples) == 0 && claudeLocalCode(s.Code)) {
		delay = claudeRelayInterval
	}
	s.Next = now.Add(delay)
}

func (s *State) recordFailure(now time.Time, retryAfter time.Duration) time.Duration {
	if s.Code == "" {
		s.Code = "no_windows"
	}
	s.Failures = min(s.Failures, 31) + 1
	delay := max(retryAfter, min(maxFailureBackoff, initialFailureBackoff<<min(s.Failures-1, 5)))
	if s.loginMissing() {
		delay = missingLoginRetry
	}
	if !s.Asks("claude") || !claudeLocalCode(s.Code) {
		s.RetryAt = now.Add(delay)
	}
	return delay
}

func (s *State) recordSuccess(now time.Time, r Result) time.Duration {
	s.Failures = 0
	if s.Code == "" {
		s.Code = "ok"
	}
	delay := defaultRefreshDelay
	for _, sample := range r.Samples {
		s.readAt(sample.AsOf)
		delay = min(delay, refreshDelay(sample.Reset.Sub(now), sample.Used))
	}
	for _, o := range r.Observations {
		s.readAt(o.AsOf)
		delay = min(delay, refreshDelay(o.Reset.Sub(now), o.UsedShare()))
	}
	if s.Adapter != "" && r.RetryAfter > delay { // it answered, and asks for a longer pause
		delay = r.RetryAfter
		s.RetryAt = now.Add(delay)
	}
	return delay
}

func (s *State) readAt(at time.Time) {
	if at.After(s.LastSuccess) {
		s.LastSuccess = at
	}
}

// refreshDelay is how long a reading serves, by the time that is left until its
// reset and by how much is used, in percent.
func refreshDelay(left time.Duration, used *float64) time.Duration {
	delay := defaultRefreshDelay
	if used != nil && *used >= nearLimitPercent {
		delay = nearLimitRefreshDelay
	}
	if left > 0 && left <= nearResetLead {
		delay = min(nearLimitRefreshDelay, max(manualRefreshCooldown, left+resetGraceDelay))
	}
	return delay
}
