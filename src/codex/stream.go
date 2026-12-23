// Package codex projects only metering fields out of local rollouts.
package codex

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"time"
)

type Tokens struct {
	Input     int64 `json:"input_tokens"`
	Cached    int64 `json:"cached_input_tokens"`
	Written   int64 `json:"cache_write_input_tokens"`
	Output    int64 `json:"output_tokens"`
	Reasoning int64 `json:"reasoning_output_tokens"`
	Total     int64 `json:"total_tokens"`
}

func (t Tokens) minus(b Tokens) Tokens {
	return Tokens{t.Input - b.Input, t.Cached - b.Cached, t.Written - b.Written,
		t.Output - b.Output, t.Reasoning - b.Reasoning, t.Total - b.Total}
}

func (t Tokens) valid() bool {
	return t.Input >= 0 && t.Output >= 0 && t.Cached >= 0 && t.Written >= 0 && t.Reasoning >= 0 &&
		t.Cached <= t.Input && t.Written <= t.Input-t.Cached && t.Reasoning <= t.Output &&
		t.Total >= t.Input && t.Total-t.Input == t.Output
}

type Window struct {
	Used    *float64 `json:"used_percent"`
	Minutes int64    `json:"window_minutes"`
	Reset   int64    `json:"resets_at"`
}
type Limits struct {
	Plan      string    `json:"plan_type,omitempty"`
	Primary   *Window   `json:"primary,omitempty"`
	Secondary *Window   `json:"secondary,omitempty"`
	AsOf      time.Time `json:"as_of"`
}

type Event struct {
	Project  string
	NoCache  bool
	File     string    `json:"file"`
	Line     int64     `json:"line"`
	Identity string    `json:"-"`
	Turn     string    `json:"-"`
	Basis    string    `json:"basis"`
	At       time.Time `json:"at"`
	Model    string    `json:"model,omitempty"`
	Tokens

	BillingAccount string `json:"billing_account,omitempty"`

	OutputMS int64 `json:"-"` // from the first output of the reply to its last, 0 if unknown
}

// ContextSample records the latest reported context window and input size.
type ContextSample struct {
	At        time.Time `json:"as_of"`
	Capacity  int64     `json:"capacity_tokens"`
	LastInput int64     `json:"last_request_input_tokens"`
}

// Cursor is committed with its events. No raw lines, paths, prompts or account IDs.
type Cursor struct {
	Context                             *ContextSample
	InheritedCounter                    bool
	Project, Provider, Account, Version string // Account is the hashed session creator.
	AccountScoped                       bool
	LastActivity                        time.Time
	Samples                             []Limits        `json:"-"`
	Messages                            []MessageTiming `json:"-"`
	Reply                               replyClock      `json:",omitzero"`
	Session                             string
	Model                               string
	ModelTurn                           string `json:",omitempty"`
	Line, Offset                        int64
	Previous                            *Tokens
	Direct                              bool
	AwaitingSnapshot                    bool
	Unpaired                            int
	High                                int64
	Limits                              *Limits
	Partial                             bool
	Turn                                string
	Started                             []string
	Parent                              string
	FirstLocalTurn                      int // One-based index in Started for legacy forks.
	Mirrored                            bool
	Skipped                             int
	Reasons                             map[string]int
	LastGap                             string
	LastGapLine                         int64
	InheritedThrough                    int64
}

// Decode required counters separately from optional cache fields. Presence on
// a sibling total must not make an incomplete response cache-comparable.
type usageFields struct {
	Tokens
	cacheKnown bool
}

func (u *usageFields) UnmarshalJSON(data []byte) error {
	type plain Tokens
	var fields struct {
		plain
		In   *int64 `json:"input_tokens"`
		Out  *int64 `json:"output_tokens"`
		Sum  *int64 `json:"total_tokens"`
		Read *int64 `json:"cached_input_tokens"`
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields.In == nil || fields.Out == nil || fields.Sum == nil {
		return errors.New("missing counters")
	}
	u.Tokens = Tokens(fields.plain)
	u.Input, u.Output, u.Total = *fields.In, *fields.Out, *fields.Sum
	if fields.Read != nil {
		u.Cached = *fields.Read
		u.cacheKnown = true
	}
	return nil
}

func (u *usageFields) value() *Tokens {
	if u == nil {
		return nil
	}
	return &u.Tokens
}

type record struct {
	At      time.Time `json:"timestamp"`
	Type    string    `json:"type"`
	Payload struct {
		Cwd           string       `json:"cwd"`
		Provider      string       `json:"model_provider"`
		Account       string       `json:"creator_account_id"`
		Version       string       `json:"cli_version"`
		AccountScoped bool         `json:"account_scoped"`
		Type          string       `json:"type"`
		ID            string       `json:"id"`
		Model         string       `json:"model"`
		Fork          string       `json:"forked_from_id"`
		Turn          string       `json:"turn_id"`
		Thread        string       `json:"thread_id"`
		Response      string       `json:"response_id"`
		Usage         *usageFields `json:"usage"`
		Boundary      *int64       `json:"subagent_history_start_ordinal"`
		Base          *struct {
			Thread string `json:"thread_id"`
		} `json:"history_base"`
		Info *struct {
			Window int64        `json:"model_context_window"`
			Total  *usageFields `json:"total_token_usage"`
			Last   *usageFields `json:"last_token_usage"`
		} `json:"info"`
		Limits *struct {
			ID string `json:"limit_id"`
			Limits
		} `json:"rate_limits"`

		BillingAccount AccountDigest `json:"billing_account_id"`
	} `json:"payload"`
}

var modelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:+-]{0,95}$`)

func Hash(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:12])
}

// AccountDigest decodes optional account metadata without keeping the original ID.
type AccountDigest string

func (a *AccountDigest) UnmarshalJSON(data []byte) error {
	*a = ""
	var id string
	if json.Unmarshal(data, &id) == nil && id != "" {
		*a = AccountDigest(Hash(id))
	}
	return nil
}

func (c *Cursor) gap(reason string) {
	if c.Reasons == nil {
		c.Reasons = make(map[string]int)
	}
	c.Reasons[reason]++
	c.Skipped++
	c.LastGapLine = c.Line
	c.LastGap = reason
}

var ErrParent = errors.New("unresolved_fork")

// DeferredFork identifies a legacy fork whose prefix needs parent turn evidence.
type DeferredFork struct{ Session, Parent string }

func (*DeferredFork) Error() string { return ErrParent.Error() }
func (*DeferredFork) Unwrap() error { return ErrParent }

// ForkPrefixMatches reports whether the parent still corroborates the prefix
// already read from the child.
func (c *Cursor) ForkPrefixMatches(parent map[string]bool) bool {
	for i, turn := range c.Started {
		if i+1 == c.FirstLocalTurn {
			return !parent[turn]
		}
		if !parent[turn] {
			return false
		}
	}
	return true
}

// Read consumes only newline-terminated records. A writer may still own the tail.
func (c *Cursor) Read(ctx context.Context, src io.Reader, parentTurns func(string) map[string]bool) ([]Event, error) {
	c.Samples = nil
	c.Messages = nil
	if c.Parent != "" && c.FirstLocalTurn == 0 && parentTurns == nil {
		return nil, &DeferredFork{Session: c.Session, Parent: c.Parent}
	}
	sr := streamReader{c: c, parentTurns: parentTurns}
	return sr.readAll(ctx, bufio.NewReaderSize(src, 64<<10))
}

func (c *Cursor) delta(total, last *Tokens) (Tokens, bool) {
	if total == nil || !total.valid() {
		c.gap("invalid_counter")
		return Tokens{}, false
	}
	if c.InheritedCounter {
		c.InheritedCounter = false
		if last != nil && *total == *last {
			c.Previous = nil
			c.High = 0
		}
	}
	// A late snapshot must never lower the baseline. Resume only once
	// the source crosses its last confirmed high-water mark.
	if total.Total < c.High {
		c.gap("counter_rollback")
		return Tokens{}, false
	}
	c.High = total.Total
	var delta Tokens
	if c.Previous == nil {
		c.Previous = total
		if last == nil || *last != *total {
			c.gap("unknown_baseline")
			return Tokens{}, false
		}
		delta = *total
	} else {
		if *total == *c.Previous {
			return Tokens{}, false
		}
		delta = total.minus(*c.Previous)
		if !delta.valid() {
			c.gap("counter_discontinuity")
			return Tokens{}, false
		}
		c.Previous = total
	}
	if last == nil || *last != delta {
		c.gap("unattributed_delta")
		return Tokens{}, false
	}
	return delta, delta.Total > 0
}
