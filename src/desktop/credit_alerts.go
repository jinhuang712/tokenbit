package desktop

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func freshCodexCredits(r index.Report, state quota.State, now time.Time) *quota.Inventory {
	inventory := state.Inventory
	if state.Client != "codex" || !state.Enabled || !state.Source.Valid() ||
		!inventory.Fresh(now) || inventory.Available <= 0 || inventory.ResetType != "codexRateLimits" {
		return nil
	}
	if !slices.ContainsFunc(r.Sources, func(s index.Source) bool {
		return s.Client == state.Client && s.Profile == state.Profile && s.Status != "disabled"
	}) {
		return nil
	}
	return inventory
}

func creditHint(r index.Report, w meter.Window, now time.Time) string {
	if w.Client != "codex" || w.Pool != "codex" || w.Stale || !w.Fresh(now) {
		return ""
	}
	for _, state := range r.Quota {
		if state.CreditsFor(w.Sample, now) == nil {
			continue
		}
		if inventory := freshCodexCredits(r, state, now); inventory != nil {
			return fmt.Sprintf(pages.Say(" 该账号还有 %s。", " This account has %s left."), pages.Amount(int64(inventory.Available), "次额度重置机会可用", "quota reset"))
		}
	}
	return ""
}

type creditAlertWindow struct {
	started time.Time
	now     time.Time
}

func notifyCredits(ctx context.Context, writer *index.Store, r index.Report, started, now time.Time) error {
	return claimCreditAlerts(ctx, writer, r, creditAlertWindow{started: started, now: now}, func(id, title, body string) {
		mygo.RunOnMain(func() {
			if ctx.Err() == nil {
				_ = mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body}).Show()
			}
		})
	})
}

type creditAlertClaimer struct {
	writer   *index.Store
	report   index.Report
	started  time.Time
	now      time.Time
	deadline time.Time
	post     func(id, title, body string)
}

func claimCreditAlerts(ctx context.Context, writer *index.Store, r index.Report, span creditAlertWindow, post func(id, title, body string)) error {
	if !r.Settings.Notices().Credits {
		return nil
	}
	c := creditAlertClaimer{
		writer:   writer,
		report:   r,
		started:  span.started,
		now:      span.now,
		deadline: span.now.Add(24 * time.Hour),
		post:     post,
	}
	for _, state := range r.Quota {
		if err := c.claimForState(ctx, state); err != nil {
			return err
		}
	}
	return nil
}

func (c creditAlertClaimer) claimForState(ctx context.Context, state quota.State) error {
	inventory := freshCodexCredits(c.report, state, c.now)
	if inventory == nil || inventory.AsOf.Before(c.started) {
		return nil
	}
	expiries := inventory.Expiries
	for i := 0; i < len(expiries); {
		expiry := expiries[i]
		if expiry.After(c.deadline) {
			break
		}
		count := countMatchingTimestamps(expiries, i)
		i += count
		if err := c.claimExpiry(ctx, state, expiry, count); err != nil {
			return err
		}
	}
	return nil
}

func countMatchingTimestamps(expiries []time.Time, start int) int {
	expiry := expiries[start]
	count := 1
	for start+count < len(expiries) && expiries[start+count].Equal(expiry) {
		count++
	}
	return count
}

func (c creditAlertClaimer) claimExpiry(ctx context.Context, state quota.State, expiry time.Time, count int) error {
	// An expiry is shared across profiles of one account. Keep its claim
	// separate from window risk alerts and retain it until the expiry passes.
	key := meter.Hash("codex-credit-expiry|" + state.Account + "|" + expiry.UTC().Format(time.RFC3339Nano))
	ok, err := c.writer.Claim(ctx, meter.Window{Key: key, Reset: expiry}, "credit_expiry")
	if err != nil || !ok {
		return err
	}
	title := pages.SubscriptionName(state.Subscription) + " · " + pages.AccountName(state.Account, c.report.Aliases) + pages.Say(" 额度重置机会即将到期", ": a quota reset is about to expire")
	body := fmt.Sprintf(pages.Say("%s将于 %s 到期。", "%s will expire on %s."), pages.Amount(int64(count), "次额度重置机会", "quota reset"), expiry.Local().Format(pages.Say("1 月 2 日 15:04", "Jan 2 at 15:04")))
	c.post(key, title, body)
	return nil
}
