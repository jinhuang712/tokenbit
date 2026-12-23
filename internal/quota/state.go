package quota

import (
	"context"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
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

func (s Source) Origin() string {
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

// One live binding per client profile and one query per shared account. Go
// allows several explicitly named keys. Aliases never grant permission.
func (s Source) Conflicts(b Source) bool {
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
		now := time.Now().UTC()
		if samples := claudeSamples(profilePath, s, now); len(samples) > 0 {
			return Result{Samples: samples}
		}
		r := ReadClaude(dir, s, now)
		if r.Code == errClaudeMissing.Error() && hasClaudeSamples(profilePath) {
			r.Code = errClaudeStale.Error()
		}
		return r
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

// loginMissing reports that OpenCode has no key yet, which is seen without
// asking anybody.
func (s State) loginMissing() bool {
	return s.Code == "go_login_missing" || s.Code == "go_active_unavailable"
}

func (s State) Due(now time.Time, manual bool) bool {
	return s.Enabled && !now.Before(s.RetryAt) && (!now.Before(s.Next) || manual && now.Sub(s.LastAttempt) >= manualRefreshCooldown)
}

// NextDue returns the earliest time after now when this enabled binding will
// become automatically eligible to run, honoring both Next and RetryAt.
func (s State) NextDue(now time.Time) time.Time {
	return s.nextGate(now, s.Next)
}

// NextManualDue returns the earliest time after now when a manual refresh can
// dispatch for this enabled binding, honoring RetryAt and manual cooldown.
func (s State) NextManualDue(now time.Time) time.Time {
	gate := s.Next
	cooldown := s.LastAttempt.Add(manualRefreshCooldown)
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
	if len(r.Samples) == 0 {
		delay = s.recordFailure(now, r.RetryAfter)
	} else {
		delay = s.recordSuccess(now, r.Samples)
	}
	if s.Client == "claude" {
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
	if s.Client != "claude" {
		s.RetryAt = now.Add(delay)
	}
	return delay
}

func (s *State) recordSuccess(now time.Time, samples []meter.Sample) time.Duration {
	s.Failures = 0
	if s.Code == "" {
		s.Code = "ok"
	}
	delay := defaultRefreshDelay
	for _, sample := range samples {
		if sample.AsOf.After(s.LastSuccess) {
			s.LastSuccess = sample.AsOf
		}
		if sample.Used != nil && *sample.Used >= 90 {
			delay = min(delay, nearLimitRefreshDelay)
		}
		if left := sample.Reset.Sub(now); left > 0 && left <= nearResetLead {
			delay = min(delay, nearLimitRefreshDelay, max(manualRefreshCooldown, left+resetGraceDelay))
		}
	}
	return delay
}
