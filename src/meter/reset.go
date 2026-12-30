package meter

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"
)

// Reset records a confirmed change to a specific quota window, in used
// percentage points. Payments are stored once even if several windows move.
type Reset struct {
	At           time.Time `json:"at"`
	Kind         string    `json:"kind"`
	Account      string    `json:"account"`
	Subscription string    `json:"subscription"`
	Pool         string    `json:"pool"`
	Minutes      int64     `json:"window_minutes"`
	Before       float64   `json:"before_used_percent"`
	After        float64   `json:"after_used_percent"`
	Cents        int64     `json:"usd_cents,omitempty"`
}

func (r *Reset) UnmarshalJSON(data []byte) error {
	type input Reset
	v := input{Before: -1, After: -1}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return ErrSettings
	}
	*r = Reset(v)
	if !r.Valid() {
		return ErrSettings
	}
	return nil
}
func (r Reset) Valid() bool {
	switch r.Kind {
	case "paid", "manual", "partial", "refill":
	default:
		return false
	}
	return ValidAccount(r.Account) && ValidSubscription(r.Subscription) && Label(r.Pool) != "" && r.Minutes > 0 && r.Minutes <= maxWindowMinutes && !r.At.IsZero() && Storable(r.At) && r.At.Equal(r.At.Truncate(time.Millisecond)) && r.After >= 0 && r.Before > r.After && r.Before <= 100 && r.Cents >= 0 && r.Cents <= 1e10
}

// SameWindow reports a reset of the same window of an account.
func (r Reset) SameWindow(o Reset) bool {
	return r.Subscription == o.Subscription && r.Account == o.Account && r.Pool == o.Pool && r.Minutes == o.Minutes
}

func (r Reset) Matches(s Sample) bool {
	return s.Origin != "agy_usage" && s.Origin != "claude_history" && r.Account == s.Account && r.Subscription == s.Subscription && r.Pool == s.Pool && r.Minutes == s.Minutes
}

// A multi-window purchase is recorded at the same instant on all affected
// windows, with the fee attached to just one of those entries.
func validResets(events []Reset) bool {
	type payment struct {
		subscription, account string
		stamp                 int64
	}
	type key struct {
		payment
		pool    string
		minutes int64
	}
	fees := map[payment]bool{}
	seen := map[key]bool{}
	for _, ev := range events {
		p := payment{ev.Subscription, ev.Account, ev.At.UnixMilli()}
		k := key{p, ev.Pool, ev.Minutes}
		if !ev.Valid() || seen[k] || ev.Cents > 0 && fees[p] {
			return false
		}
		seen[k] = true
		if ev.Cents > 0 {
			fees[p] = true
		}
	}
	return true
}

func SaveReset(dir string, event Reset) error {
	if !event.Valid() || event.At.After(time.Now()) {
		return ErrSettings
	}
	return editPreferences(dir, func(p *Preferences) error {
		p.Resets = append(p.Resets, event)
		return nil
	})
}

func RemoveReset(dir string, event Reset) error {
	event.At = event.At.UTC()
	return editPreferences(dir, func(p *Preferences) error {
		for i, v := range p.Resets {
			v.At = v.At.UTC()
			if v == event {
				p.Resets = slices.Delete(p.Resets, i, i+1)
				return nil
			}
		}
		return ErrSettings
	})
}

func billingKey(subscription, account string) string {
	if subscription != "" && account != "" {
		return subscription + ":" + account
	}
	return subscription
}

func (p Preferences) BillingOverride(subscription, account string) int {
	return p.BillingDays[billingKey(subscription, account)]
}

func (p Preferences) BillingDay(subscription, account string) int {
	if v := p.BillingOverride(subscription, account); v != 0 {
		return v
	}
	if v := p.BillingDays[subscription]; v != 0 {
		return v
	}
	return max(1, p.BillingDays["default"])
}

// SaveBilling applies a local billing cycle anchor and an optional recorded payment.
// A day of zero removes the override for this subscription or account.
func SaveBilling(dir, subscription, account string, day int, payment *Payment) error {
	if !ValidSubscription(subscription) || account != "" && !ValidAccount(account) || day < 0 || day > 31 {
		return ErrSettings
	}
	key := billingKey(subscription, account)
	return editPreferences(dir, func(p *Preferences) error {
		p.setBillingDay(key, day)
		return p.addPayment(subscription, account, payment)
	})
}

func (p *Preferences) setBillingDay(key string, day int) {
	if day == 0 {
		delete(p.BillingDays, key)
		return
	}
	if p.BillingDays == nil {
		p.BillingDays = map[string]int{}
	}
	p.BillingDays[key] = day
}

func (p *Preferences) addPayment(subscription, account string, payment *Payment) error {
	if payment == nil {
		return nil
	}
	if payment.Subscription != subscription || payment.Account != account || payment.At.After(time.Now()) {
		return ErrSettings
	}
	for _, v := range p.Payments {
		if v.Subscription == subscription && v.Account == account && v.Kind == payment.Kind && v.At.Equal(payment.At) {
			return ErrSettings
		}
	}
	p.Payments = append(p.Payments, *payment)
	return nil
}

// AddPayment records a payment and leaves the billing day alone.
func AddPayment(dir string, payment Payment) error {
	return editPreferences(dir, func(p *Preferences) error {
		return p.addPayment(payment.Subscription, payment.Account, &payment)
	})
}

func RemovePayment(dir string, payment Payment) error {
	payment.At = payment.At.UTC()
	return editPreferences(dir, func(p *Preferences) error {
		for i, v := range p.Payments {
			v.At = v.At.UTC()
			if v == payment {
				p.Payments = slices.Delete(p.Payments, i, i+1)
				return nil
			}
		}
		return ErrSettings
	})
}

// LatestReset finds the last confirmed change to this window as of now.
func (s Sample) LatestReset(resets []Reset, now time.Time) Reset {
	var last Reset
	for _, reset := range resets {
		if reset.Matches(s) && reset.At.After(last.At) && !reset.At.After(now) {
			last = reset
		}
	}
	return last
}
