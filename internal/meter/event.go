// Package meter holds the sanitized facts adapters may persist.
package meter

import (
	"regexp"
	"time"

	"github.com/jinhuang712/tokenbit/internal/codex"
)

type Event struct {
	// Optional timing evidence goes into the local timing index separately.
	// A visible Codex message and an OpenCode response have different scopes.
	Turn      string `json:"-"`
	ElapsedMS int64  `json:"-"`
	ToFirstMS *int64 `json:"-"`

	// The writing of the reply, from its first output to its last, thinking
	// and tool calls included. Only recorded times count: without a recorded
	// start OutputMS stays zero. Claude's reply spans several rows, so the two
	// ends are kept to join them.
	OutputFrom  time.Time `json:"output_from,omitzero"`
	OutputUntil time.Time `json:"output_until,omitzero"`
	OutputMS    int64     `json:"output_ms,omitempty"`

	ExtraProfile    bool      `json:"extra_profile,omitempty"`
	Profile         string    `json:"profile,omitempty"`
	Creator         string    `json:"creator,omitempty"`
	AccountConflict bool      `json:"account_conflict,omitempty"`
	Version         string    `json:"version,omitempty"`
	WriteHour       int64     `json:"cache_write_1h,omitempty"`
	MirrorSession   string    `json:"mirror_session,omitempty"`
	MirrorIDs       []string  `json:"mirror_ids,omitempty"`
	ID              string    `json:"id"`      // Stable across observations, namespaced by adapter or shared request ID.
	Session         string    `json:"session"` // hashed
	At              time.Time `json:"at"`
	Line            int64     `json:"line"`
	Client          string    `json:"client"` // codex, claude, opencode, gemini, antigravity, antigravity-cli
	Provider        string    `json:"provider"`
	Connection      string    `json:"connection"`        // sanitized connection name on this client
	Account         string    `json:"account,omitempty"` // hashed
	Project         string    `json:"project"`           // hash of cleaned project path
	Model           string    `json:"model"`
	Basis           string    `json:"basis"`
	NoCache         bool      `json:"cache_unknown,omitempty"` // exclude from denominator and cost if unknown
	NoUsage         bool      `json:"activity_only,omitempty"`
	ReportedUSD     *float64  `json:"reported_usd,omitempty"` // raw source figure, not an actual charge
	Revised         time.Time `json:"revised_at,omitzero"`
	codex.Tokens              // input INCLUDES cache read and write, output INCLUDES reasoning
}

func Hash(s string) string {
	if s == "" {
		return ""
	}
	return codex.Hash(s)
}

var label = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._:+/-]{0,127}$")

func Label(s string) string {
	if label.MatchString(s) {
		return s
	}
	return ""
}

// LimitRejection is evidence about one failed request. A denial does
// not measure utilization or identify the paying account.
type LimitRejection struct {
	ResetPassed bool      `json:"reset_passed"`
	Client      string    `json:"client"`
	Origin      string    `json:"origin"`
	Profile     string    `json:"profile"`
	Session     string    `json:"session"`
	Account     string    `json:"account"`
	Period      string    `json:"period"`
	AsOf        time.Time `json:"as_of"`
	Reset       time.Time `json:"resets_at"`
}

type Batch struct {
	OpenCodeLoginStore string
	Rejections         []LimitRejection
	Events             []Event
	Gaps               map[string]int
	Partial            bool
	Offset, Line       int64
}

func (b *Batch) Gap(reason string) {
	if b.Gaps == nil {
		b.Gaps = make(map[string]int)
	}
	b.Gaps[reason]++
}
