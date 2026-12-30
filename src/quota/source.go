// Package quota contains opt-in read-only quota providers.
package quota

import (
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// Source is a local, explicitly authorized refresh binding. Never persist
// tokens, login names, paths or the raw response with a reading.
type Source struct {
	Adapter      string `json:"adapter,omitempty"` // whom to ask; empty for what Tokenbit asks by itself
	Client       string `json:"client"`
	Profile      string `json:"profile"`
	Account      string `json:"account"`
	Subscription string `json:"subscription"`
	KeyEnv       string `json:"key_env,omitempty"`
}

type Result struct {
	Subject string // hashed credential identity for checking an existing pin
	Samples []meter.Sample
	// Observations are all readings of an adapter, those in Samples included.
	Observations []meter.Observation
	Inventory    *Inventory `json:"reset_inventory,omitempty"`
	Code         string     // partial_response retains valid windows, other failures have no samples
	RetryAfter   time.Duration
}

func (s Source) Sample(pool string, at, reset time.Time, minutes int64, used float64) meter.Sample {
	return meter.Sample{Client: s.Client, Profile: s.Profile, Account: s.Account, Subscription: s.Subscription, Pool: pool, AsOf: at.UTC(), Reset: reset.UTC(), Minutes: minutes, Used: &used, Fixed: true}
}

// Unnamed reports a binding of Claude Code that was made before its account was
// known, and carries the name of its folder instead.
func (s Source) Unnamed() bool { return s.Asks("claude") && s.Account == "claude-"+s.Profile }

// ID names the binding in the index. That of a source without an adapter must
// never change, since the grants of its owner are kept under it.
func (s Source) ID() string {
	key := s.Client + "|" + s.Profile + "|" + s.Account + "|" + s.Subscription + "|" + s.KeyEnv
	if s.Adapter != "" {
		key += "|" + s.Adapter
	}
	return meter.Hash(key)
}

// Asks reports a source that Tokenbit asks by itself with the login of this
// client. An adapter can use the same login, and is still asked its own way.
func (s Source) Asks(client string) bool { return s.Adapter == "" && s.Client == client }
