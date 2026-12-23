// Package quota contains opt-in read-only quota providers.
package quota

import (
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// Source is a local, explicitly authorized refresh binding. Never persist
// tokens, login names, paths or the raw response with a reading.
type Source struct {
	Client       string `json:"client"`
	Profile      string `json:"profile"`
	Account      string `json:"account"`
	Subscription string `json:"subscription"`
	KeyEnv       string `json:"key_env,omitempty"`
}

type Result struct {
	Subject    string // hashed credential identity for checking an existing pin
	Samples    []meter.Sample
	Inventory  *Inventory `json:"reset_inventory,omitempty"`
	Code       string     // partial_response retains valid windows, other failures have no samples
	RetryAfter time.Duration
}

func (s Source) Sample(pool string, at, reset time.Time, minutes int64, used float64) meter.Sample {
	return meter.Sample{Client: s.Client, Profile: s.Profile, Account: s.Account, Subscription: s.Subscription, Pool: pool, AsOf: at.UTC(), Reset: reset.UTC(), Minutes: minutes, Used: &used, Fixed: true}
}

func (s Source) ID() string {
	return meter.Hash(s.Client + "|" + s.Profile + "|" + s.Account + "|" + s.Subscription + "|" + s.KeyEnv)
}
