package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

type QuotaAction struct {
	Source          quota.Source
	Enable, Refresh bool
	Done            chan struct{} // Optional acknowledgement of a completed refresh.
}

// Only the desktop writes these records. Readers see the public part of a
// binding and its gauges at the same observation revision. Never export Pin.
type quotaBinding struct {
	quota.State
	Pin string `json:"pin,omitempty"`
	// Renew lets the next query replace the pin, since the owner switched the
	// source off and on again. It ends with the first key that is read.
	Renew bool `json:"renew,omitempty"`
}

func readQuota(ctx context.Context, tx *sql.Tx) ([]quotaBinding, bool, error) {
	invalid := false
	rows, err := tx.QueryContext(ctx, "SELECT key,value FROM metadata WHERE key GLOB 'quota:*' ORDER BY key")
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	var all []quotaBinding
	for rows.Next() {
		var b quotaBinding
		var key string
		var data []byte
		if err := rows.Scan(&key, &data); err != nil {
			return nil, false, err
		}
		if json.Unmarshal(data, &b) != nil || !b.Source.Valid() || b.Failures < 0 || key != "quota:"+b.ID() {
			invalid = true
			continue
		}
		all = append(all, b)
	}
	return all, invalid, rows.Err()
}

func (s *Store) bindings(ctx context.Context) ([]quotaBinding, error) {
	var all []quotaBinding
	err := s.withReadTx(ctx, func(tx *sql.Tx) error {
		var err error
		all, _, err = readQuota(ctx, tx)
		if isMissingTableError(err, "metadata") {
			all = nil
			return nil
		}
		return err
	})
	return all, err
}

func (r *Report) quotaStatus(ctx context.Context, tx *sql.Tx, desktop bool, now time.Time, resets []meter.Reset) error {
	bindings, invalid, err := readQuota(ctx, tx)
	r.QuotaError = invalid
	for _, b := range bindings {
		if !desktop && !quotaMatchesFilter(b.State, r.Filter) {
			continue
		}
		if inv := b.Inventory; inv != nil {
			inv.Stale = r.inventoryIsStale(b.State, inv, now, resets)
		}
		r.Quota = append(r.Quota, b.State)
	}
	return err
}

func quotaMatchesFilter(state quota.State, f Filter) bool {
	if f.Account != "" && state.Account != f.Account {
		return false
	}
	if f.Client != "" && state.Client != f.Client {
		return false
	}
	if f.Profile != "" && state.Profile != f.Profile {
		return false
	}
	return f.Subscription == "" || state.Subscription == f.Subscription
}

func (r *Report) inventoryIsStale(state quota.State, inv *quota.Inventory, now time.Time, resets []meter.Reset) bool {
	active := slices.ContainsFunc(r.Sources, func(src Source) bool {
		return src.Client == state.Client && src.Profile == state.Profile && src.Status != "disabled"
	})
	if !state.Enabled || !active || state.Client != "codex" || inv.ResetType != "codexRateLimits" || !inv.Fresh(now) {
		return true
	}
	for _, reset := range resets {
		if reset.Subscription == state.Subscription && reset.Account == state.Account && !reset.At.Before(inv.AsOf) && !reset.At.After(now) {
			return true
		}
	}
	return false
}

func (s *Store) saveQuota(ctx context.Context, b quotaBinding, samples []meter.Sample) error {
	key := "quota:" + b.ID()
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO metadata VALUES(?,?)", key, data); err != nil {
			return err
		}
		if err = writeQuotaSamples(ctx, tx, b, key, samples); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE observation SET revision=revision+1 WHERE id=1")
		return err
	})
}

// keepGoKey writes down the key that a source is bound to. What an earlier key
// read goes, since that key may have belonged to another account.
func (s *Store) keepGoKey(ctx context.Context, before, now quotaBinding) error {
	if before.Pin == now.Pin && before.Renew == now.Renew {
		return nil
	}
	if before.Pin != "" && before.Pin != now.Pin {
		err := s.withWriteTx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "DELETE FROM windows WHERE file=?", "quota:"+now.ID())
			return err
		})
		if err != nil {
			return err
		}
	}
	return s.saveQuota(ctx, now, nil)
}

func writeQuotaSamples(ctx context.Context, tx *sql.Tx, b quotaBinding, key string, samples []meter.Sample) error {
	if len(samples) == 0 {
		return nil
	}
	// Agy has no stable owner. Replace the whole set so a new login cannot
	// inherit a group or a forecast from a previous login.
	if b.Client == "antigravity-cli" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM windows WHERE file=?", key); err != nil {
			return err
		}
	}
	w := &writer{ctx: ctx, tx: tx}
	defer w.close()
	for _, a := range samples {
		a.Origin = b.Origin()
		// Status lines have no account attestation.
		if b.Client == "claude" {
			a.Fixed = false
		}
		if err := w.sample(key, a); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) quotaPath(src quota.Source, roots []Root) string {
	profiles, err := loadProfiles(s.dir, roots)
	if err != nil {
		return ""
	}
	prefs, err := meter.ReadPreferences(s.dir)
	if err != nil || slices.Contains(prefs.Disabled, src.Client) {
		return ""
	}
	for _, p := range profiles {
		if p.Client != src.Client || p.id != src.Profile || p.extra && (p.Client == "antigravity-cli" || src.UsesOpenCodeLogin()) {
			continue
		}
		if src.UsesOpenCodeLogin() {
			path, err := canonicalRoot(p.Path)
			if err != nil || profileID(p.Client, path) != p.id {
				return ""
			}
			return path
		}
		return p.Path
	}
	return ""
}

func (s *Store) ClaudeStatus(ctx context.Context, roots []Root, account, profile string, input io.Reader) (string, error) {
	all, err := s.bindings(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		return "", errors.New("index_unavailable")
	}
	for _, b := range all {
		if b.Enabled && b.Client == "claude" && b.Account == account && b.Profile == profile {
			if path := s.quotaPath(b.Source, roots); path != "" {
				return quota.CaptureClaudeContext(ctx, quota.ClaudeCaptureTarget{
					Dir:          s.dir,
					Source:       b.Source,
					ProjectsRoot: path,
					Now:          time.Now().UTC(),
				}, input)
			}
		}
	}
	return "", errors.New("relay_disabled")
}

// A single owner sequences changes and completion. Disabling a binding
// cancels its worker, and even a late response cannot resurrect the grant.
type quotaSlot struct {
	quotaBinding
	job    *quotaJob
	manual bool
}

// Saved logins and environment variables can point to the same credential.
// Reserve the pin before dispatch, including while the request is in flight.
func (slot *quotaSlot) reserveGoKey(slots map[string]*quotaSlot, fp string) string {
	if slot.Pin != "" && slot.Pin != fp && !slot.Renew {
		return "credential_changed"
	}
	for _, other := range slots {
		if slot != other && other.Enabled && other.Client == "opencode" && fp == other.Pin {
			return "duplicate_credential"
		}
	}
	slot.Pin, slot.Renew = fp, false
	return ""
}

func (slot *quotaSlot) enable(src quota.Source) {
	slot.Source = src
	slot.Code = "pending"
	slot.Inventory = nil
	slot.Next = slot.RetryAt
	slot.Enabled = true
	slot.Renew = slot.Pin != ""
	slot.LocalAsOf = time.Time{}
}

func (slot *quotaSlot) disable() {
	if slot.job != nil {
		slot.job.cancel()
		slot.job = nil
	}
	if slot.Code == "credential_changed" { // nobody was asked, so nobody has to be spared
		slot.Failures, slot.RetryAt = 0, time.Time{}
	}
	slot.manual = false
	slot.Code = "disabled"
	slot.Inventory = nil
	slot.Next = time.Time{}
	slot.Enabled = false
	slot.LocalAsOf = time.Time{}
}

func (slot *quotaSlot) nextWake(now time.Time) time.Time {
	if slot.manual {
		return slot.NextManualDue(now)
	}
	return slot.NextDue(now)
}

type quotaSlots map[string]*quotaSlot

func (slots quotaSlots) hasConflict(src quota.Source) bool {
	for _, other := range slots {
		if other.Enabled && src.Conflicts(other.Source) {
			return true
		}
	}
	return false
}

func (slots quotaSlots) markRefresh(now time.Time) []*quotaSlot {
	var active []*quotaSlot
	for _, slot := range slots {
		if slot.job == nil {
			if !slot.Due(now, true) {
				continue
			}
			slot.manual = true
		}
		active = append(active, slot)
	}
	return active
}

func (slots quotaSlots) cancelAll() {
	for _, slot := range slots {
		if slot.job != nil {
			slot.job.cancel()
		}
	}
}
