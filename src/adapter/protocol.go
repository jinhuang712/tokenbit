package adapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// Protocol v1: an adapter gets one JSON object on standard input and answers
// with one JSON object per line. The last line says {"type":"done"}, and only
// then, with exit code 0, does any line before it count. Clients, providers and
// subscriptions go by the names in the manifest.

// ErrProtocol reports an answer that is not one of this protocol. It tells the
// line and never what is in it.
var ErrProtocol = errors.New("invalid_protocol")

const (
	maxLine     = 1 << 20
	typeDone    = "done"
	typeReading = "observation"
	statusOK    = "ok"
	noClient    = "?" // which the sanitizer refuses
)

type wireRequest struct {
	Protocol      int             `json:"protocol"`
	Op            string          `json:"op"`
	Adapter       string          `json:"adapter"`
	ReadScopes    []ResolvedScope `json:"read_scopes"`
	Client        string          `json:"client,omitempty"`
	BuiltinClient string          `json:"builtin_client,omitempty"`
	Profile       string          `json:"profile,omitempty"`
	Cursor        *Cursor         `json:"cursor,omitempty"`
	SnapshotID    string          `json:"snapshot_id,omitempty"`
	MaxEvents     int             `json:"max_events,omitempty"`
	Subscription  string          `json:"subscription,omitempty"`
	AccountRef    string          `json:"account_ref,omitempty"`
}

// wireOwner names a client: one of the adapter, or one that Tokenbit reads,
// about which an adapter can only tell what goes with it.
type wireOwner struct {
	Type          string `json:"type"`
	Client        string `json:"client"`
	BuiltinClient string `json:"builtin_client"`
	Profile       string `json:"profile"`
}

type wireProfile struct {
	Type    string `json:"type"`
	Client  string `json:"client"`
	Profile string `json:"profile"`
	Name    string `json:"name"`
}

type wireConnection struct {
	wireOwner
	Connection string `json:"connection"`
	Provider   string `json:"provider"`
	Model      string `json:"model"`
}

type wireHint struct {
	wireOwner
	Subscription string    `json:"subscription"`
	Connection   string    `json:"connection"`
	AccountRef   string    `json:"account_ref"`
	Last         time.Time `json:"last_sign"`
}

type wireOffer struct {
	wireOwner
	Subscription string `json:"subscription"`
	AccountRef   string `json:"account_ref"`
}

type wireWatch struct {
	Type string `json:"type"`
	Path string `json:"path"`
}

type wireUsage struct {
	Type        string    `json:"type"`
	ID          string    `json:"id"`
	Client      string    `json:"client"`
	Profile     string    `json:"profile"`
	SessionRef  string    `json:"session_ref"`
	ProjectPath string    `json:"project_path"`
	AccountRef  string    `json:"account_ref"`
	CreatorRef  string    `json:"creator_ref"`
	Provider    string    `json:"provider"`
	Connection  string    `json:"connection"`
	Model       string    `json:"model"`
	Version     string    `json:"version"`
	At          time.Time `json:"at"`
	RevisedAt   time.Time `json:"revised_at"`

	Input        int64  `json:"input_tokens"`  // cache reads and writes included
	Output       int64  `json:"output_tokens"` // reasoning included
	Total        *int64 `json:"total_tokens"`  // input and output, which it is without this
	CacheRead    int64  `json:"cache_read_tokens"`
	CacheWrite   int64  `json:"cache_write_tokens"`
	CacheWrite1h int64  `json:"cache_write_1h_tokens"`
	Reasoning    int64  `json:"reasoning_tokens"`
	CacheUnknown bool   `json:"cache_unknown"`
	ActivityOnly bool   `json:"activity_only"`

	ReportedUSD *float64  `json:"reported_usd"`
	OutputMS    int64     `json:"output_ms"`
	ElapsedMS   int64     `json:"elapsed_ms"`
	ToFirstMS   *int64    `json:"to_first_ms"`
	OutputFrom  time.Time `json:"output_from"`
	OutputUntil time.Time `json:"output_until"`
}

type wireRejection struct {
	Type       string    `json:"type"`
	Client     string    `json:"client"`
	Profile    string    `json:"profile"`
	SessionRef string    `json:"session_ref"`
	AccountRef string    `json:"account_ref"`
	Period     string    `json:"period"`
	At         time.Time `json:"at"`
	Reset      time.Time `json:"resets_at"`
}

type wireObservation struct {
	Type          string                `json:"type"`
	Kind          meter.ObservationKind `json:"kind"`
	Client        string                `json:"client"`
	BuiltinClient string                `json:"builtin_client"`
	Profile       string                `json:"profile"`
	AccountRef    string                `json:"account_ref"`
	Subscription  string                `json:"subscription"`
	Pool          string                `json:"pool"`
	Label         string                `json:"label"`
	AsOf          time.Time             `json:"as_of"`
	Reset         time.Time             `json:"resets_at"`
	Period        string                `json:"period"`
	Minutes       int64                 `json:"window_minutes"`
	UsedPercent   *float64              `json:"used_percent"`
	FixedReset    bool                  `json:"fixed_reset"`
	Currency      string                `json:"currency"`
	Remaining     *float64              `json:"remaining"`
	TotalAmount   *float64              `json:"total_amount"`
	UsedAmount    *float64              `json:"used_amount"`
	LimitAmount   *float64              `json:"limit_amount"`
	Available     *int                  `json:"available"`
	ResetType     string                `json:"reset_type"`
	Expiries      []time.Time           `json:"expiries"`
}

type wireGap struct {
	Type   string `json:"type"`
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

type wireUsageDone struct {
	Type       string `json:"type"`
	Mode       string `json:"mode"`
	SnapshotID string `json:"snapshot_id"`
	NextCursor Cursor `json:"next_cursor"`
	Complete   bool   `json:"complete"`
}

type wireQuotaDone struct {
	Type       string `json:"type"`
	Status     string `json:"status"`
	SubjectRef string `json:"subject_ref"`
	RetryAfter int64  `json:"retry_after_seconds"`
}

// lineError tells which line is wrong, and why in words that are not from it.
func lineError(n int, reason string) error {
	return fmt.Errorf("%w: line %d: %s", ErrProtocol, n, reason)
}

// lineReader hands each line of an answer to the reader of its type.
type lineReader struct {
	readers map[string]func([]byte) error
	n       int  // of the line
	ended   bool // by the line of type done
}

func (r *lineReader) take(line []byte) error {
	r.n++
	line = bytes.TrimSpace(line)
	switch {
	case len(line) == 0:
		return nil
	case r.ended:
		return lineError(r.n, "something follows the line of type done")
	case len(line) > maxLine:
		return lineError(r.n, "longer than 1 MB")
	}
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(line, &head) != nil {
		return lineError(r.n, "not a JSON object")
	}
	read := r.readers[head.Type]
	if read == nil {
		return lineError(r.n, "a type that this request does not have")
	}
	if err := read(line); err != nil {
		return lineError(r.n, jsonReason(err))
	}
	r.ended = head.Type == typeDone
	return nil
}

// readLines reads a whole answer. Nothing may come after the last line, and
// without a last one the answer was cut off.
func readLines(data []byte, readers map[string]func([]byte) error) error {
	r := lineReader{readers: readers}
	for line := range bytes.Lines(data) {
		if err := r.take(line); err != nil {
			return err
		}
	}
	if !r.ended {
		return fmt.Errorf("%w: the line of type done is missing", ErrProtocol)
	}
	return nil
}

// reading decodes the lines of one type strictly and hands them on.
func reading[T any](take func(T)) func([]byte) error {
	return func(line []byte) error {
		var v T
		if err := decodeStrict(line, &v); err != nil {
			return err
		}
		take(v)
		return nil
	}
}

// names gives what a line speaks of the name that it has outside. Only the
// sanitizer decides whether the adapter may speak of it.
type names struct{ m Manifest }

func (n names) own(local string) string {
	if local == "" || strings.HasPrefix(local, "ext.") {
		return local
	}
	return extID(n.m.ID, local)
}

func (n names) client(own, builtin string) string {
	switch {
	case builtin == "":
		return n.own(own)
	case own == "":
		return builtin
	}
	return noClient // both at once is neither
}

func (n names) provider(name string) string {
	if slices.Contains(n.m.providerIDs(), name) {
		return extID(n.m.ID, name)
	}
	return name
}

func decodeDiscovery(m Manifest, data []byte) (DiscoveryResult, error) {
	var out DiscoveryResult
	n := names{m}
	err := readLines(data, map[string]func([]byte) error{
		"profile": reading(func(v wireProfile) {
			out.Profiles = append(out.Profiles, ProfileDiscovery{Client: n.own(v.Client), Profile: v.Profile, Name: v.Name})
		}),
		"connection": reading(func(v wireConnection) {
			out.Connections = append(out.Connections, ConnectionDiscovery{
				Client: n.client(v.Client, v.BuiltinClient), Profile: v.Profile, Connection: v.Connection, Provider: n.provider(v.Provider), Model: v.Model,
			})
		}),
		"subscription_hint": reading(func(v wireHint) {
			out.Hints = append(out.Hints, SubscriptionHint{
				Subscription: n.own(v.Subscription), Client: n.client(v.Client, v.BuiltinClient), Profile: v.Profile, Connection: v.Connection, Account: v.AccountRef, Last: v.Last,
			})
		}),
		"quota_offer": reading(func(v wireOffer) {
			out.Offers = append(out.Offers, QuotaOffer{
				Subscription: n.own(v.Subscription), Client: n.client(v.Client, v.BuiltinClient), Profile: v.Profile, Account: v.AccountRef,
			})
		}),
		"watch_path": reading(func(v wireWatch) { out.WatchPaths = append(out.WatchPaths, v.Path) }),
		typeDone:     reading(func(struct{ Type string }) {}),
	})
	return out, err
}

func decodeUsage(m Manifest, data []byte) (UsageResult, error) {
	var out UsageResult
	n := names{m}
	err := readLines(data, map[string]func([]byte) error{
		"usage":     reading(func(v wireUsage) { out.Events = append(out.Events, v.event(n)) }),
		"rejection": reading(func(v wireRejection) { out.Rejections = append(out.Rejections, v.rejection(n)) }),
		typeReading: reading(func(v wireObservation) { out.Observations = append(out.Observations, v.observation(n)) }),
		"gap": reading(func(v wireGap) {
			if out.Gaps == nil {
				out.Gaps = map[string]int{}
			}
			out.Gaps[v.Reason] += v.Count
		}),
		typeDone: reading(func(v wireUsageDone) {
			out.Mode, out.SnapshotID, out.NextCursor, out.Complete = v.Mode, v.SnapshotID, v.NextCursor, v.Complete
		}),
	})
	return out, err
}

func decodeQuota(m Manifest, data []byte) (QuotaResult, error) {
	var out QuotaResult
	n, wait := names{m}, int64(0)
	err := readLines(data, map[string]func([]byte) error{
		typeReading: reading(func(v wireObservation) { out.Observations = append(out.Observations, v.observation(n)) }),
		typeDone:    reading(func(v wireQuotaDone) { out.Code, out.Subject, wait = v.Status, v.SubjectRef, v.RetryAfter }),
	})
	if err != nil {
		return QuotaResult{}, err
	}
	if wait < 0 || wait > int64(MaxRetryAfter/time.Second) {
		return QuotaResult{}, fmt.Errorf("%w: retry", ErrResult)
	}
	if out.Code == statusOK {
		out.Code = ""
	}
	out.RetryAfter = time.Duration(wait) * time.Second
	return out, nil
}

func (v wireUsage) event(n names) meter.Event {
	total := v.Input + v.Output
	if v.Total != nil {
		total = *v.Total
	}
	return meter.Event{
		ID: v.ID, Client: n.own(v.Client), Profile: v.Profile, Session: v.SessionRef, Project: v.ProjectPath, Account: v.AccountRef, Creator: v.CreatorRef,
		Provider: n.provider(v.Provider), Connection: v.Connection, Model: v.Model, Version: v.Version, At: v.At, Revised: v.RevisedAt,
		Input: v.Input, Output: v.Output, Total: total, Cached: v.CacheRead, Written: v.CacheWrite, WriteHour: v.CacheWrite1h, Reasoning: v.Reasoning,
		NoCache: v.CacheUnknown, NoUsage: v.ActivityOnly, ReportedUSD: v.ReportedUSD,
		OutputMS: v.OutputMS, ElapsedMS: v.ElapsedMS, ToFirstMS: v.ToFirstMS, OutputFrom: v.OutputFrom, OutputUntil: v.OutputUntil,
	}
}

func (v wireRejection) rejection(n names) meter.LimitRejection {
	return meter.LimitRejection{Client: n.own(v.Client), Profile: v.Profile, Session: v.SessionRef, Account: v.AccountRef, Period: v.Period, AsOf: v.At, Reset: v.Reset}
}

func (v wireObservation) observation(n names) meter.Observation {
	return meter.Observation{
		Kind: v.Kind, Client: n.client(v.Client, v.BuiltinClient), Profile: v.Profile, Account: v.AccountRef, Subscription: n.own(v.Subscription),
		Pool: v.Pool, Label: v.Label, AsOf: v.AsOf, Reset: v.Reset, Period: v.Period, Minutes: v.Minutes, UsedPercent: v.UsedPercent, FixedReset: v.FixedReset,
		Currency: v.Currency, Remaining: v.Remaining, TotalAmount: v.TotalAmount, UsedAmount: v.UsedAmount, LimitAmount: v.LimitAmount,
		Available: v.Available, ResetType: v.ResetType, Expiries: v.Expiries,
	}
}
