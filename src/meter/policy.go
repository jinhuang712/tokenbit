package meter

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"time"
)

// Preferences are local to Tokenbit. A rule is an assertion about a specific
// route over an explicit interval, never a guess based on model family.
type Preferences struct {
	Resets        []Reset           `json:"resets,omitempty"`
	Aliases       map[string]string `json:"account_aliases,omitempty"`
	BillingDays   map[string]int    `json:"billing_days,omitempty"`
	Plans         map[string]string `json:"plans,omitempty"` // the plan of a subscription
	Disabled      []string          `json:"disabled"`
	Bindings      []Binding         `json:"bindings"`
	Payments      []Payment         `json:"payments"`
	Prices        []Price           `json:"prices"`
	Windows       []Sample          `json:"windows"`
	Notifications bool              `json:"notifications"` // that a quota may run out early
	// CreditNotifications follows Notifications until it is set.
	CreditNotifications *bool `json:"credit_notifications,omitempty"`
}
type Binding struct {
	Profile        string    `json:"profile,omitempty"`
	Creator        string    `json:"creator,omitempty"`
	RequestAccount string    `json:"request_account,omitempty"`
	Target         string    `json:"assign_account,omitempty"`
	Client         string    `json:"client"`
	Connection     string    `json:"connection"`
	Account        string    `json:"account,omitempty"`
	Session        string    `json:"session,omitempty"`
	From           time.Time `json:"from"`
	Until          time.Time `json:"until,omitzero"`
	Subscription   string    `json:"subscription"`
	Kind           string    `json:"kind"` // included, extra, free, unknown
}
type Payment struct {
	Account      string    `json:"account,omitempty"`
	Subscription string    `json:"subscription"`
	Kind         string    `json:"kind"` // subscription or extra
	At           time.Time `json:"at"`
	Cents        int64     `json:"usd_cents"`
}

const PreferencesFile = "preferences.json"

var ErrSettings = errors.New("invalid_preferences")

func ReadPreferences(dir string) (Preferences, error) {
	f, created, err := openOrCreatePreferences(dir)
	if err != nil {
		return Preferences{}, err
	}
	if created {
		return Preferences{Notifications: true}, nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil || len(b) > 4<<20 {
		return Preferences{}, ErrSettings
	}
	return DecodePreferences(b)
}

func openOrCreatePreferences(dir string) (*os.File, bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = root.Close() }()
	for range 2 {
		f, err := root.Open(PreferencesFile)
		if !errors.Is(err, os.ErrNotExist) {
			return f, false, err
		}
		created, err := root.OpenFile(PreferencesFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		switch {
		case errors.Is(err, os.ErrExist):
			continue
		case err != nil:
			return nil, false, err
		}
		_, err = created.WriteString("{\n  \"disabled\": [],\n  \"notifications\": true,\n  \"bindings\": [],\n  \"payments\": [],\n  \"prices\": [],\n  \"windows\": []\n}\n")
		return nil, true, errors.Join(err, created.Close())
	}
	return nil, false, ErrSettings
}
func DecodePreferences(data []byte) (Preferences, error) {
	var p Preferences
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return p, ErrSettings
	}
	if !p.valid() {
		return p, ErrSettings
	}
	return p, nil
}
func allValid[T any](items []T, check func(T) bool) bool {
	for _, item := range items {
		if !check(item) {
			return false
		}
	}
	return true
}

func (p Preferences) valid() bool {
	return p.validNames() && allValid(p.Disabled, Known) &&
		allValid(p.Bindings, Binding.Valid) &&
		validResets(p.Resets) &&
		allValid(p.Payments, Payment.valid) &&
		allValid(p.Prices, Price.valid) &&
		allValid(p.Windows, validWindowPreference)
}

// validNames checks what is kept by the name of an account or subscription.
func (p Preferences) validNames() bool {
	for id, name := range p.Aliases {
		if !ValidAccount(id) || !ValidAlias(name) {
			return false
		}
	}
	for name, day := range p.BillingDays {
		if Label(name) == "" || day < 1 || day > 31 {
			return false
		}
	}
	for subscription, plan := range p.Plans {
		if !ValidPlan(subscription, plan) {
			return false
		}
	}
	return true
}

// Valid reports a rule that can be kept.
func (b Binding) Valid() bool {
	if !b.validLabels() || !b.validAccountScope() {
		return false
	}
	switch b.Kind {
	case "included", "extra", "free", "unknown":
		return true
	default:
		return false
	}
}
func (b Binding) validLabels() bool {
	if !Known(b.Client) || Label(b.Connection) == "" || Label(b.Subscription) == "" || b.From.IsZero() {
		return false
	}
	if !b.Until.IsZero() && !b.Until.After(b.From) {
		return false
	}
	return Label(b.Account) == b.Account && Label(b.Session) == b.Session &&
		Label(b.Profile) == b.Profile && Label(b.Creator) == b.Creator &&
		Label(b.RequestAccount) == b.RequestAccount
}
func (b Binding) validAccountScope() bool {
	if b.Target != "" && (!ValidAccount(b.Target) || b.Profile == "" && b.Session == "" && b.RequestAccount == "") {
		return false
	}
	if b.Account != "" && (b.Creator != "" || b.RequestAccount != "" || b.Target != "") {
		return false
	}
	return b.RequestAccount == "" || b.Target == "" || b.Target == b.RequestAccount
}
func (v Payment) valid() bool {
	return (v.Account == "" || ValidAccount(v.Account)) && Label(v.Subscription) != "" && !v.At.IsZero() && v.Cents > 0 && v.Cents <= 1e10 && (v.Kind == "subscription" || v.Kind == "extra")
}
func validWindowPreference(v Sample) bool {
	return v.Valid() && v.Origin == "" && Known(v.Client) && Label(v.Pool) != "" && Label(v.Subscription) != "" && ValidAccount(v.Account)
}
func Known(client string) bool {
	switch client {
	case "codex", "claude", "claude-desktop", "opencode", "gemini", "antigravity", "antigravity-cli":
		return true
	}
	return false
}
func (p Preferences) Bind(e Event) (subscription, kind, reason string) {
	a := p.Resolve(e)
	return a.Subscription, a.Kind, a.Basis
}

// SetBinding edits only Tokenbit's preferences. Split an existing interval
// at the new boundary, preserving both older and already scheduled changes.
func SetBinding(dir string, b Binding) error { return SaveBinding(dir, b, "") }

// RemoveBinding takes one rule away. Those beside it keep their time.
func RemoveBinding(dir string, b Binding) error {
	return editPreferences(dir, func(p *Preferences) error {
		n := len(p.Bindings)
		p.Bindings = slices.DeleteFunc(p.Bindings, func(a Binding) bool { return a.SameScope(b) && a.From.Equal(b.From) })
		if len(p.Bindings) == n {
			return ErrSettings
		}
		return nil
	})
}

// SaveBinding preserves adjacent ranges and saves the local display alias in
// the same atomic replacement. It never edits an external profile.
func SaveBinding(dir string, b Binding, alias string) error {
	return editPreferences(dir, func(p *Preferences) error {
		if alias != "" {
			if err := p.setAlias(b.Target, alias); err != nil {
				return err
			}
		}
		p.applyBinding(b)
		return nil
	})
}

// RenameAccount is display-only. It must not turn a creator into a payer.
func RenameAccount(dir, id, alias string) error {
	return editPreferences(dir, func(p *Preferences) error { return p.setAlias(id, alias) })
}
func (p *Preferences) setAlias(id, alias string) error {
	if !ValidAccount(id) {
		return ErrSettings
	}
	if alias == "" {
		delete(p.Aliases, id)
		return nil
	}
	if !ValidAlias(alias) {
		return ErrSettings
	}
	if p.Aliases == nil {
		p.Aliases = map[string]string{}
	}
	p.Aliases[id] = alias
	return nil
}
func (p *Preferences) applyBinding(b Binding) {
	if b.Until.IsZero() {
		b.Until = p.nextBindingBoundary(b)
	}
	keep := make([]Binding, 0, len(p.Bindings)+2)
	for _, a := range p.Bindings {
		if !a.SameScope(b) || !bindingsOverlap(a, b) {
			keep = append(keep, a)
			continue
		}
		keep = appendSplitBinding(keep, a, b)
	}
	keep = append(keep, b)
	p.Bindings = keep
}

// An open-ended edit stops at the next scheduled change or existing end.
func (p *Preferences) nextBindingBoundary(b Binding) time.Time {
	var until time.Time
	for _, a := range p.Bindings {
		if !a.SameScope(b) {
			continue
		}
		for _, t := range [2]time.Time{a.From, a.Until} {
			if t.After(b.From) && (until.IsZero() || t.Before(until)) {
				until = t
			}
		}
	}
	return until
}

func bindingsOverlap(a, b Binding) bool {
	if !a.Until.IsZero() && !a.Until.After(b.From) {
		return false
	}
	return b.Until.IsZero() || a.From.Before(b.Until)
}

func appendSplitBinding(keep []Binding, a, b Binding) []Binding {
	if a.From.Before(b.From) {
		left := a
		left.Until = b.From
		keep = append(keep, left)
	}
	if !b.Until.IsZero() && (a.Until.IsZero() || a.Until.After(b.Until)) {
		right := a
		right.From = b.Until
		keep = append(keep, right)
	}
	return keep
}

func editPreferences(dir string, mutate func(*Preferences) error) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ErrSettings
	}
	defer func() { _ = root.Close() }()
	data, err := readRegularPreferences(root)
	if err != nil {
		return err
	}
	p, err := DecodePreferences(data)
	if err != nil {
		return err
	}
	if err = mutate(&p); err != nil {
		return err
	}
	out, err := encodePreferences(p)
	if err != nil {
		return err
	}
	return replacePreferences(root, data, out)
}

func readRegularPreferences(root *os.Root) ([]byte, error) {
	info, err := root.Lstat(PreferencesFile)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return nil, ErrSettings
	}
	return root.ReadFile(PreferencesFile)
}

func encodePreferences(p Preferences) ([]byte, error) {
	out, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	if len(out)+1 > 4<<20 {
		return nil, ErrSettings
	}
	if _, err = DecodePreferences(out); err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

const (
	tempNonceBytes = 8
	tempFilePerm   = 0600
)

func replacePreferences(root *os.Root, expected, out []byte) error {
	var nonce [tempNonceBytes]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	tmpName := ".binding-" + hex.EncodeToString(nonce[:])
	tmp, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, tempFilePerm)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmpName) }()
	_, err = tmp.Write(out)
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err != nil {
		return err
	}
	check, err := root.ReadFile(PreferencesFile)
	if err != nil || !bytes.Equal(expected, check) {
		return ErrSettings
	}
	return root.Rename(tmpName, PreferencesFile)
}
