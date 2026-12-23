package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// What the owner alone knows about a subscription: what was paid, on which day
// its month begins, and which resets of a quota have happened.

const (
	paymentCommand = "payment"
	billingCommand = "billing"
	resetCommand   = "reset"

	centsPerDollar = 100
	centRounding   = 1e-5
	maxPayment     = 1e8 // dollars
	lastDay        = 31
)

type recordFlags struct {
	subscription, account, at, kind, usd string
	pool, before, after                  string
	minutes                              int64
	day                                  int
}

type paymentRow struct {
	Subscription string    `json:"subscription"`
	Account      string    `json:"account,omitempty"`
	Kind         string    `json:"kind"`
	At           time.Time `json:"at"`
	USD          float64   `json:"usd"`
}

type resetRow struct {
	Subscription string    `json:"subscription"`
	Account      string    `json:"account"`
	Pool         string    `json:"pool"`
	Minutes      int64     `json:"window_minutes"`
	Kind         string    `json:"kind"`
	At           time.Time `json:"at"`
	Before       float64   `json:"before_used_percent"`
	After        float64   `json:"after_used_percent"`
	USD          float64   `json:"usd,omitempty"`
}

// changed runs an edit and returns what it is about from before and after.
func changed[T any](dir string, p meter.Preferences, of func(meter.Preferences) T, edit func() error) (map[string]any, error) {
	before := of(p)
	if err := edit(); err != nil {
		return nil, errors.Join(meter.ErrSettings, err)
	}
	after, err := meter.ReadPreferences(dir)
	if err != nil {
		return nil, errors.Join(meter.ErrSettings, err)
	}
	return map[string]any{"schema_version": schemaVersion, "before": before, "after": of(after)}, nil
}

func listed(name string, rows any) (map[string]any, error) {
	return map[string]any{"schema_version": schemaVersion, name: rows}, nil
}

// ---- payments ----

func runPayment(args []string, out *json.Encoder, stderr io.Writer) int {
	return runSetting(paymentCommand, args, out, stderr, paymentResult)
}

func paymentResult(action string, args []string) (map[string]any, error) {
	var raw recordFlags
	err := parseSettingFlags(paymentCommand, args, func(fs *flag.FlagSet) error {
		switch action {
		case "add":
			fs.StringVar(&raw.usd, "usd", "", "")
		case "remove":
		case "list":
			return nil
		default:
			return paymentError("use list, add or remove")
		}
		fs.StringVar(&raw.subscription, "subscription", "", "")
		fs.StringVar(&raw.account, "account", "", "")
		fs.StringVar(&raw.at, "at", "", "")
		fs.StringVar(&raw.kind, "kind", "", "")
		return nil
	})
	if err != nil {
		return nil, err
	}
	dir, p, err := settings()
	if err != nil {
		return nil, err
	}
	switch action {
	case "add":
		return addPayment(dir, p, raw)
	case "remove":
		return removePayment(dir, p, raw)
	}
	return listed("payments", paymentRows(p))
}

func paymentError(reason string) error { return cliArgError{command: paymentCommand, reason: reason} }

func paymentRows(p meter.Preferences) []paymentRow {
	out := make([]paymentRow, 0, len(p.Payments))
	for _, v := range p.Payments {
		out = append(out, paymentRow{v.Subscription, v.Account, v.Kind, v.At, float64(v.Cents) / centsPerDollar})
	}
	slices.SortStableFunc(out, func(a, b paymentRow) int { return b.At.Compare(a.At) })
	return out
}

func addPayment(dir string, p meter.Preferences, raw recordFlags) (map[string]any, error) {
	at, err := raw.owner(paymentCommand)
	if err != nil {
		return nil, err
	}
	cents, err := parseCents(raw.usd, paymentCommand)
	if err != nil {
		return nil, err
	}
	v := meter.Payment{Subscription: raw.subscription, Account: raw.account, Kind: cmp.Or(raw.kind, "subscription"), At: at, Cents: cents}
	switch {
	case cents == 0:
		return nil, paymentError("--usd is required")
	case v.Kind != "subscription" && v.Kind != "extra":
		return nil, paymentError("--kind is subscription or extra")
	case slices.ContainsFunc(p.Payments, func(o meter.Payment) bool {
		o.Cents = v.Cents
		return samePayment(o, v)
	}):
		return nil, paymentError("this payment is already recorded")
	}
	return changed(dir, p, paymentRows, func() error { return meter.AddPayment(dir, v) })
}

func samePayment(a, b meter.Payment) bool {
	a.At, b.At = a.At.UTC(), b.At.UTC()
	return a == b
}

func removePayment(dir string, p meter.Preferences, raw recordFlags) (map[string]any, error) {
	at, err := raw.owner(paymentCommand)
	if err != nil {
		return nil, err
	}
	v, err := only(paymentCommand, p.Payments, func(v meter.Payment) bool {
		return v.Subscription == raw.subscription && v.Account == raw.account && v.At.Equal(at) && (raw.kind == "" || v.Kind == raw.kind)
	})
	if err != nil {
		return nil, err
	}
	return changed(dir, p, paymentRows, func() error { return meter.RemovePayment(dir, v) })
}

// ---- billing days ----

func runBilling(args []string, out *json.Encoder, stderr io.Writer) int {
	return runSetting(billingCommand, args, out, stderr, billingResult)
}

func billingResult(action string, args []string) (map[string]any, error) {
	var raw recordFlags
	err := parseSettingFlags(billingCommand, args, func(fs *flag.FlagSet) error {
		switch action {
		case "set":
			fs.IntVar(&raw.day, "day", 0, "")
		case "remove":
		case "list":
			return nil
		default:
			return billingError("use list, set or remove")
		}
		fs.StringVar(&raw.subscription, "subscription", "", "")
		fs.StringVar(&raw.account, "account", "", "")
		return nil
	})
	if err != nil {
		return nil, err
	}
	dir, p, err := settings()
	if err != nil {
		return nil, err
	}
	if action == "list" {
		return listed("billing_days", billingDays(p))
	}
	if err := raw.checkOwner(billingCommand); err != nil {
		return nil, err
	}
	if action == "set" && (raw.day < 1 || raw.day > lastDay) {
		return nil, billingError("--day is 1 to 31")
	}
	if action == "remove" && p.BillingOverride(raw.subscription, raw.account) == 0 {
		return nil, billingError("no billing day is recorded there")
	}
	return changed(dir, p, billingDays, func() error {
		return meter.SaveBilling(dir, raw.subscription, raw.account, raw.day, nil)
	})
}

func billingError(reason string) error { return cliArgError{command: billingCommand, reason: reason} }

// billingDays keeps an empty set from reading as null.
func billingDays(p meter.Preferences) map[string]int {
	if p.BillingDays == nil {
		return map[string]int{}
	}
	return p.BillingDays
}

// ---- resets ----

func runReset(args []string, out *json.Encoder, stderr io.Writer) int {
	return runSetting(resetCommand, args, out, stderr, resetResult)
}

func resetResult(action string, args []string) (map[string]any, error) {
	var raw recordFlags
	err := parseSettingFlags(resetCommand, args, func(fs *flag.FlagSet) error {
		switch action {
		case "add":
			for name, v := range map[string]*string{"kind": &raw.kind, "before": &raw.before, "after": &raw.after, "usd": &raw.usd} {
				fs.StringVar(v, name, "", "")
			}
		case "remove":
		case "list":
			return nil
		default:
			return resetError("use list, add or remove")
		}
		fs.Int64Var(&raw.minutes, "window-minutes", 0, "")
		for name, v := range map[string]*string{"subscription": &raw.subscription, "account": &raw.account, "pool": &raw.pool, "at": &raw.at} {
			fs.StringVar(v, name, "", "")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dir, p, err := settings()
	if err != nil {
		return nil, err
	}
	switch action {
	case "add":
		return addReset(dir, p, raw)
	case "remove":
		return removeReset(dir, p, raw)
	}
	return listed("resets", resetRows(p))
}

func resetError(reason string) error { return cliArgError{command: resetCommand, reason: reason} }

func resetRows(p meter.Preferences) []resetRow {
	out := make([]resetRow, 0, len(p.Resets))
	for _, v := range p.Resets {
		out = append(out, resetRow{v.Subscription, v.Account, v.Pool, v.Minutes, v.Kind, v.At, v.Before, v.After, float64(v.Cents) / centsPerDollar})
	}
	slices.SortStableFunc(out, func(a, b resetRow) int { return b.At.Compare(a.At) })
	return out
}

func addReset(dir string, p meter.Preferences, raw recordFlags) (map[string]any, error) {
	at, err := raw.owner(resetCommand)
	if err != nil {
		return nil, err
	}
	cents, err := parseCents(raw.usd, resetCommand)
	if err != nil {
		return nil, err
	}
	before, errBefore := strconv.ParseFloat(raw.before, 64)
	after, errAfter := strconv.ParseFloat(cmp.Or(raw.after, "0"), 64)
	if errBefore != nil || errAfter != nil || !(after >= 0 && before > after && before <= 100) {
		return nil, resetError("--before and --after are used percent, and the use must fall: 100 >= before > after >= 0")
	}
	v := meter.Reset{
		At: at.Truncate(time.Millisecond), Kind: cmp.Or(raw.kind, "manual"), Account: raw.account, Subscription: raw.subscription,
		Pool: raw.pool, Minutes: raw.minutes, Before: before, After: after, Cents: cents,
	}
	if !v.Valid() {
		return nil, resetError("--account, --pool and --window-minutes are required as in tokenbit windows, --kind is manual, paid, partial or refill")
	}
	if slices.ContainsFunc(p.Resets, func(o meter.Reset) bool { return o.SameWindow(v) && o.At.Equal(v.At) }) {
		return nil, resetError("this reset is already recorded")
	}
	return changed(dir, p, resetRows, func() error { return meter.SaveReset(dir, v) })
}

func removeReset(dir string, p meter.Preferences, raw recordFlags) (map[string]any, error) {
	at, err := raw.owner(resetCommand)
	if err != nil {
		return nil, err
	}
	want := meter.Reset{Account: raw.account, Subscription: raw.subscription, Pool: raw.pool, Minutes: raw.minutes}
	v, err := only(resetCommand, p.Resets, func(v meter.Reset) bool { return v.SameWindow(want) && v.At.Equal(at) })
	if err != nil {
		return nil, err
	}
	return changed(dir, p, resetRows, func() error { return meter.RemoveReset(dir, v) })
}

// ---- shared ----

func (raw recordFlags) checkOwner(command string) error {
	if meter.Label(raw.subscription) == "" {
		return cliArgError{command: command, reason: "--subscription is required"}
	}
	if raw.account != "" && !meter.ValidAccount(raw.account) {
		return cliArgError{command: command, reason: "--account is an account key from tokenbit discover"}
	}
	return nil
}

// owner checks whose record it is, and reads when it happened.
func (raw recordFlags) owner(command string) (time.Time, error) {
	if err := raw.checkOwner(command); err != nil {
		return time.Time{}, err
	}
	now := time.Now()
	at, err := parseTimeBound(raw.at, command, now.Local())
	if err != nil {
		return time.Time{}, err
	}
	if at == nil || at.After(now) {
		return time.Time{}, cliArgError{command: command, reason: "--at is required, and cannot be in the future"}
	}
	return *at, nil
}

// only finds the one record that is meant, so that nothing else is removed.
func only[T any](command string, all []T, match func(T) bool) (T, error) {
	var found T
	n := 0
	for _, v := range all {
		if match(v) {
			found = v
			n++
		}
	}
	switch n {
	case 0:
		return found, cliArgError{command: command, reason: "no record matches (tokenbit " + command + " list shows them)"}
	case 1:
		return found, nil
	}
	return found, cliArgError{command: command, reason: "several records match, name more of its fields"}
}

// parseCents reads dollars. An empty amount is none.
func parseCents(raw, command string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	usd, err := strconv.ParseFloat(raw, 64)
	cents := math.Round(usd * centsPerDollar)
	if err != nil || !(cents >= 1 && usd <= maxPayment) || math.Abs(usd*centsPerDollar-cents) > centRounding {
		return 0, cliArgError{command: command, reason: "--usd is a positive amount in dollars with at most two decimals"}
	}
	return int64(cents), nil
}
