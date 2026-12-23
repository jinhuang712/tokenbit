package quota

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// Inventory is an account-scoped observation of earned reset credits.
// Available is the provider's count. Expiries include only the times it reports.
type Inventory struct {
	Stale     bool        `json:"stale"`
	Available int         `json:"available"`
	AsOf      time.Time   `json:"as_of"`
	ResetType string      `json:"reset_type"`
	Expiries  []time.Time `json:"expiries,omitempty"`
}

// Fresh reports whether the observed count can still be used. An expiry
// invalidates the snapshot until the provider reports a new count.
func (i *Inventory) Fresh(now time.Time) bool {
	if i == nil || i.Stale || i.AsOf.IsZero() || i.AsOf.After(now) || now.Sub(i.AsOf) > meter.WindowTTL {
		return false
	}
	for _, expiry := range i.Expiries {
		if !expiry.After(now) {
			return false
		}
	}
	return true
}

// Credits apply to the account. Only project individual standard Codex
// windows, never special pools or the sum of overlapping windows.
func (s State) CreditsFor(a meter.Sample, now time.Time) *Inventory {
	if s.Client != "codex" || !s.Enabled || !s.Valid() || s.Account != a.Account || s.Subscription != a.Subscription {
		return nil
	}
	// Codex logs and authenticated RPCs attest the same account across
	// profiles. A manual import does not supply that evidence.
	if s.Profile != a.Profile && a.Origin != "codex_log" && a.Origin != "codex_rpc" {
		return nil
	}
	if a.Client != "codex" || a.Pool != "codex" || (a.Minutes != 300 && a.Minutes != 10080) {
		return nil
	}
	inv := s.Inventory
	if !inv.Fresh(now) || inv.Available < 0 || inv.ResetType != "codexRateLimits" {
		return nil
	}
	return inv
}

func codexInventory(raw json.RawMessage, at time.Time) *Inventory {
	const resetType = "codexRateLimits"
	var credits struct {
		Available *int `json:"availableCount"`
		Credits   []struct {
			ResetType string `json:"resetType"`
			Status    string `json:"status"`
			ExpiresAt *int64 `json:"expiresAt"`
		} `json:"credits"`
	}
	if json.Unmarshal(raw, &credits) != nil || credits.Available == nil ||
		*credits.Available < 0 || len(credits.Credits) > *credits.Available {
		return nil
	}
	inventory := &Inventory{Available: *credits.Available, AsOf: at, ResetType: resetType}
	for _, credit := range credits.Credits {
		if credit.ResetType != resetType || credit.Status != "available" {
			return nil
		}
		if credit.ExpiresAt == nil {
			continue
		}
		expiry := time.Unix(*credit.ExpiresAt, 0).UTC()
		if *credit.ExpiresAt <= 0 || expiry.Year() < 1 || expiry.Year() > 9999 {
			return nil
		}
		inventory.Expiries = append(inventory.Expiries, expiry)
	}
	slices.SortFunc(inventory.Expiries, time.Time.Compare)
	return inventory
}
