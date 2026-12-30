package adapter

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// The sanitizer stands between an adapter and everything that Tokenbit keeps.
// It trusts nothing: an adapter speaks only for itself, whatever it writes, and
// what could name a person, a folder or a key becomes a digest. It builds every
// result anew, so that a field that it does not know of never gets through.

const (
	basisAdapter = "adapter"
	originUsage  = "adapter_usage"
	originQuota  = "adapter_quota"
	defaultRoute = "default"

	maxWatched     = 32
	maxTokens      = 1_000_000_000_000 // of one request, as in the index
	maxMillis      = int64(24 * time.Hour / time.Millisecond)
	maxReportedUSD = 1e6

	// maxAhead is how far the clock of a service may be ahead of this one. The
	// latest reading counts, so that one from next year would count until then.
	// It is left out, and is missing under this reason.
	maxAhead  = 10 * time.Minute
	gapFuture = "future_observation"
)

var (
	// plainRef is a name that says nothing about a person or a folder by its
	// form: no address and no path has it.
	plainRef = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,47}$")
	plainID  = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._:+-]{0,127}$")
	digest   = regexp.MustCompile("^[0-9a-f]{24}$")
	// plainToken is what a cursor can hold, since the index keeps it as it is.
	plainToken = regexp.MustCompile("^[a-zA-Z0-9._~:=,;|+-]*$")
)

// Sanitizer cleans the results of one adapter.
type Sanitizer struct {
	id, factPrefix string
	clients        map[string]bool // of its own, by their full names
	enriched       map[string]bool // built-in ones that its manifest speaks of
	subscriptions  map[string]bool
	modes          []string
	scopes         []string
	now            func() time.Time
}

// NewSanitizer prepares the boundary for the adapter that a manifest describes.
func NewSanitizer(m Manifest) Sanitizer {
	s := Sanitizer{
		id: m.ID, factPrefix: "ext:" + m.ID + ":", modes: m.UsageModes, now: time.Now,
		clients: map[string]bool{}, enriched: map[string]bool{}, subscriptions: map[string]bool{},
	}
	for _, id := range m.clientIDs() {
		s.clients[extID(m.ID, id)] = true
	}
	for _, id := range m.subscriptionIDs() {
		s.subscriptions[extID(m.ID, id)] = true
	}
	for _, c := range m.Candidates {
		if c.BuiltinClient != "" {
			s.enriched[c.BuiltinClient] = true
		}
	}
	if scopes, err := m.ResolveReadScopes(); err == nil {
		s.scopes = idsOf(scopes, func(v ResolvedScope) string { return v.Path })
	}
	return s
}

// ref replaces what an adapter names somebody or something with. The same text
// gives another digest for another adapter and for another field.
func (s Sanitizer) ref(field, raw string) string {
	if raw == "" {
		return ""
	}
	return meter.Hash(s.factPrefix + field + ":" + raw)
}

// session is a digest within one profile, as the ID of an event is: many tools
// count their sessions from one, too.
func (s Sanitizer) session(req UsageRequest, raw string) string {
	return s.ref("session_ref", s.eventPrefix(req.Client, req.Profile)+raw)
}

func (s Sanitizer) account(raw string) string { return s.ref("account_ref", raw) }

// profile keeps a plain name, by which the owner knows the profile.
func (s Sanitizer) profile(raw string) string {
	if plainRef.MatchString(raw) {
		return raw
	}
	return s.ref("profile", raw)
}

// route keeps the name of a connection as the settings of a client have it.
func (s Sanitizer) route(raw string) string {
	return cmp.Or(cleanName(raw), s.ref("connection", raw), defaultRoute)
}

// eventPrefix begins the ID of every event of a source. Many tools count from
// one in each profile, so that an ID alone would stand for several requests.
// None of its parts can hold a colon.
func (s Sanitizer) eventPrefix(client, profile string) string {
	return s.factPrefix + strings.TrimPrefix(client, extID(s.id, "")) + ":" + profile + ":"
}

func (s Sanitizer) factID(req UsageRequest, raw string) string {
	if !plainEventID(raw) {
		raw = s.ref("id", raw)
	}
	return s.eventPrefix(req.Client, req.Profile) + raw
}

func plainEventID(raw string) bool { return plainID.MatchString(raw) && !drive.MatchString(raw) }

// about reports a client that the adapter may tell something about.
func (s Sanitizer) about(client string) bool { return s.clients[client] || s.enriched[client] }

// cleanAll cleans each of a list, and fails for the first that breaks a rule.
func cleanAll[T any](what string, list []T, most int, clean func(T) (T, bool)) ([]T, error) {
	if len(list) > most {
		return nil, fmt.Errorf("%w: more than %d %s", ErrResult, most, what)
	}
	var out []T
	for i, one := range list {
		cleaned, ok := clean(one)
		if !ok {
			return nil, fmt.Errorf("%w: %s %d", ErrResult, what, i)
		}
		out = append(out, cleaned)
	}
	return out, nil
}

// Discovery cleans what an adapter found.
func (s Sanitizer) Discovery(r DiscoveryResult) (DiscoveryResult, error) {
	var out DiscoveryResult
	var err [5]error
	out.Profiles, err[0] = cleanAll("profiles", r.Profiles, MaxDiscovered, s.foundProfile)
	out.Connections, err[1] = cleanAll("connections", r.Connections, MaxDiscovered, s.foundConnection)
	out.Hints, err[2] = cleanAll("subscription hints", r.Hints, MaxDiscovered, s.foundHint)
	out.Offers, err[3] = cleanAll("quota offers", r.Offers, MaxDiscovered, s.foundOffer)
	out.WatchPaths, err[4] = cleanAll("watch paths", r.WatchPaths, maxWatched, s.watched)
	if failed := cmp.Or(err[0], err[1], err[2], err[3], err[4]); failed != nil {
		return DiscoveryResult{}, failed
	}
	seen := map[[2]string]bool{}
	out.Profiles = slices.DeleteFunc(out.Profiles, func(p ProfileDiscovery) bool {
		key := [2]string{p.Client, p.Profile}
		again := seen[key]
		seen[key] = true
		return again
	})
	return out, out.Validate()
}

func (s Sanitizer) foundProfile(p ProfileDiscovery) (ProfileDiscovery, bool) {
	p.Profile, p.Name = s.profile(p.Profile), cleanText(p.Name) // without a name people see the profile
	return p, s.clients[p.Client] && p.Profile != ""
}

func (s Sanitizer) foundConnection(c ConnectionDiscovery) (ConnectionDiscovery, bool) {
	c.Profile, c.Connection = s.profile(c.Profile), s.route(c.Connection)
	c.Provider, c.Model = cleanName(c.Provider), cleanModel(c.Model)
	return c, s.about(c.Client)
}

func (s Sanitizer) foundHint(h SubscriptionHint) (SubscriptionHint, bool) {
	h.Profile, h.Account, h.Last = s.profile(h.Profile), s.account(h.Account), h.Last.UTC()
	if h.Connection != "" {
		h.Connection = s.route(h.Connection)
	}
	return h, s.about(h.Client) && s.subscriptions[h.Subscription]
}

func (s Sanitizer) foundOffer(o QuotaOffer) (QuotaOffer, bool) {
	o.Profile = cmp.Or(s.profile(o.Profile), defaultRoute)
	o.Account = cmp.Or(s.account(o.Account), s.unnamed(o.Client, o.Profile))
	return o, s.about(o.Client) && s.subscriptions[o.Subscription]
}

// watched accepts only what the manifest says that the adapter reads.
func (s Sanitizer) watched(p string) (string, bool) {
	p = filepath.Clean(p)
	return p, filepath.IsAbs(p) && slices.ContainsFunc(s.scopes, func(scope string) bool { return within(p, scope) })
}

// Usage cleans the usage of the profile that was asked for.
func (s Sanitizer) Usage(req UsageRequest, r UsageResult) (UsageResult, error) {
	if !s.clients[req.Client] || !plainRef.MatchString(req.Profile) {
		return UsageResult{}, fmt.Errorf("%w: client", ErrResult)
	}
	if err := s.checkProgress(req, r); err != nil {
		return UsageResult{}, err
	}
	if len(r.Gaps) >= MaxResultGaps {
		return UsageResult{}, fmt.Errorf("%w: too many gaps", ErrResult)
	}
	out := UsageResult{Mode: r.Mode, SnapshotID: r.SnapshotID, Gaps: r.Gaps, NextCursor: r.NextCursor, Complete: r.Complete}
	out.NextCursor.Stamp = out.NextCursor.Stamp.UTC()
	var err [3]error
	out.Events, err[0] = cleanAll("events", r.Events, MaxResultEvents, func(e meter.Event) (meter.Event, bool) { return s.event(req, e) })
	out.Rejections, err[1] = cleanAll("rejections", r.Rejections, MaxResultRejections, func(v meter.LimitRejection) (meter.LimitRejection, bool) { return s.rejection(req, v) })
	where := quotaScope{client: req.Client, profile: req.Profile, origin: originUsage}
	out.Observations, err[2] = cleanAll("observations", r.Observations, MaxResultObservations, where.cleaner(s))
	if failed := cmp.Or(err[0], err[1], err[2]); failed != nil {
		return UsageResult{}, failed
	}
	if err := out.Validate(); err != nil {
		return UsageResult{}, err
	}
	return s.withoutFuture(out), nil
}

// withoutFuture leaves out the readings of a time that has yet to come, and
// counts them as missing. The rest of the result has nothing to do with them.
func (s Sanitizer) withoutFuture(r UsageResult) UsageResult {
	timely := slices.DeleteFunc(slices.Clone(r.Observations), func(o meter.Observation) bool { return !s.timely(o) })
	early := len(r.Observations) - len(timely)
	if early == 0 {
		return r
	}
	gaps := map[string]int{}
	maps.Copy(gaps, r.Gaps)
	gaps[gapFuture] = min(gaps[gapFuture]+early, MaxGapCount)
	r.Observations, r.Gaps = timely, gaps
	return r
}

// checkProgress checks how a result goes on from the one before it.
func (s Sanitizer) checkProgress(req UsageRequest, r UsageResult) error {
	switch {
	case !slices.Contains(s.modes, r.Mode):
		return fmt.Errorf("%w: a mode that the manifest does not have", ErrResult)
	case !plainToken.MatchString(r.NextCursor.Token):
		return fmt.Errorf("%w: a token holds letters, digits and ._~:=,;|+-", ErrCursor)
	case r.SnapshotID != "" && !plainRef.MatchString(r.SnapshotID):
		return fmt.Errorf("%w: snapshot_id", ErrResult)
	case req.SnapshotID != "" && (r.Mode != ModeSnapshot || r.SnapshotID != req.SnapshotID):
		return ErrSnapshot
	}
	return nil
}

// speaksFor reports a line about the client and the profile that were asked
// for, or one that names neither.
func (s Sanitizer) speaksFor(req UsageRequest, client, profile string) bool {
	return (client == "" || client == req.Client) && (profile == "" || s.profile(profile) == req.Profile)
}

func (s Sanitizer) event(req UsageRequest, e meter.Event) (meter.Event, bool) {
	if e.ID == "" || !s.speaksFor(req, e.Client, e.Profile) || !validUsage(e) {
		return meter.Event{}, false
	}
	return meter.Event{
		ID: s.factID(req, e.ID), Client: req.Client, Profile: req.Profile, Basis: basisAdapter,
		Session: s.session(req, e.Session), Account: s.account(e.Account), Creator: s.ref("creator_ref", e.Creator),
		Project: cmp.Or(s.ref("project_path", e.Project), meter.Unknown), Model: cmp.Or(cleanModel(e.Model), meter.Unknown),
		Provider: cmp.Or(cleanName(e.Provider), meter.Unknown), Connection: s.route(e.Connection), Version: cleanName(e.Version),
		At: e.At.UTC(), Revised: e.Revised.UTC(), OutputFrom: e.OutputFrom.UTC(), OutputUntil: e.OutputUntil.UTC(),
		OutputMS: knownSpan(e.OutputMS), ElapsedMS: knownSpan(e.ElapsedMS), ToFirstMS: firstOf(e),
		Tokens: e.Tokens, WriteHour: e.WriteHour, NoCache: e.NoCache, NoUsage: e.NoUsage, ReportedUSD: e.ReportedUSD,
	}, true
}

// knownSpan forgets a time that no reply takes: a computer that slept through
// one is no reason to refuse it.
func knownSpan(ms int64) int64 {
	if ms > maxMillis {
		return 0
	}
	return ms
}

func firstOf(e meter.Event) *int64 {
	if e.ToFirstMS == nil || knownSpan(*e.ToFirstMS) != *e.ToFirstMS {
		return nil
	}
	return e.ToFirstMS
}

// validUsage checks that the figures of a request go together, with the bounds
// that the index has.
func validUsage(e meter.Event) bool {
	if e.NoUsage && (e.Tokens != codex.Tokens{} || e.WriteHour != 0) {
		return false
	}
	return validTimes(e) && reportable(e.ReportedUSD) && validCounts(e.Tokens) && upTo(e.WriteHour, e.Written)
}

func validTimes(e meter.Event) bool {
	return !e.At.IsZero() && meter.Storable(e.At.UTC(), e.Revised.UTC(), e.OutputFrom.UTC(), e.OutputUntil.UTC()) &&
		e.OutputMS >= 0 && e.ElapsedMS >= 0 && (e.ToFirstMS == nil || *e.ToFirstMS >= 0)
}

func reportable(usd *float64) bool { return usd == nil || *usd >= 0 && *usd <= maxReportedUSD }

func upTo(n, most int64) bool { return n >= 0 && n <= most }

func validCounts(t codex.Tokens) bool {
	return upTo(t.Total, maxTokens) && upTo(t.Input, t.Total) && t.Total-t.Input == t.Output &&
		upTo(t.Cached, t.Input) && upTo(t.Written, t.Input-t.Cached) && upTo(t.Reasoning, t.Output)
}

func (s Sanitizer) rejection(req UsageRequest, v meter.LimitRejection) (meter.LimitRejection, bool) {
	out := meter.LimitRejection{
		Client: req.Client, Origin: basisAdapter, Profile: req.Profile, Account: s.account(v.Account),
		Period: cleanName(v.Period), AsOf: v.AsOf.UTC(), Reset: v.Reset.UTC(),
	}
	if v.Session != "" {
		out.Session = s.session(req, v.Session)
	}
	return out, s.speaksFor(req, v.Client, v.Profile) && validRejection(out)
}

// unnamed is the account of an adapter that names none: whoever is signed in to
// this profile of the client now. In two profiles that can be two people, whose
// quotas have nothing to do with each other.
func (s Sanitizer) unnamed(client, profile string) string {
	return s.ref("unnamed_account", client+":"+profile)
}

// quotaScope is whose quota a reading has to be about. An empty account or
// subscription is up to the adapter.
type quotaScope struct{ client, profile, account, subscription, origin string }

func (q quotaScope) cleaner(s Sanitizer) func(meter.Observation) (meter.Observation, bool) {
	return func(o meter.Observation) (meter.Observation, bool) { return s.observation(q, o) }
}

// covers reports a reading of the quota that was asked for, as far as it says
// whose it is.
func (q quotaScope) covers(account, subscription string) bool {
	same := func(asked, stated string) bool { return asked == "" || stated == "" || stated == asked }
	return same(q.account, account) && same(q.subscription, subscription)
}

func (s Sanitizer) observation(q quotaScope, o meter.Observation) (meter.Observation, bool) {
	stated := s.account(o.Account)
	if !s.speaksFor(UsageRequest{Client: q.client, Profile: q.profile}, o.Client, o.Profile) || !q.covers(stated, o.Subscription) {
		return meter.Observation{}, false
	}
	// Whose it is comes from here and never from the adapter: a reading without
	// an adapter would pass for one of Tokenbit's own.
	o.Adapter, o.Origin, o.Client, o.Profile = s.id, q.origin, q.client, q.profile
	o.Account = cmp.Or(q.account, stated, s.unnamed(q.client, q.profile))
	o.Subscription = cmp.Or(o.Subscription, q.subscription)
	o.Pool, o.Period, o.ResetType = cmp.Or(cleanName(o.Pool), s.ref("pool", o.Pool)), cleanName(o.Period), cleanName(o.ResetType)
	o.Label, o.AsOf, o.Reset = cleanText(o.Label), o.AsOf.UTC(), o.Reset.UTC()
	o.Expiries = slices.Clone(o.Expiries)
	for i := range o.Expiries {
		o.Expiries[i] = o.Expiries[i].UTC()
	}
	return o, s.subscriptions[o.Subscription] && o.Valid()
}

func (s Sanitizer) timely(o meter.Observation) bool { return !o.AsOf.After(s.now().Add(maxAhead)) }

// Quota cleans the answer about the quota that was asked for.
func (s Sanitizer) Quota(req QuotaRequest, r QuotaResult) (QuotaResult, error) {
	if !s.about(req.Client) || !s.subscriptions[req.Subscription] || !req.valid() {
		return QuotaResult{}, fmt.Errorf("%w: offer", ErrResult)
	}
	where := quotaScope{client: req.Client, profile: req.Profile, account: req.Account, subscription: req.Subscription, origin: originQuota}
	list, err := cleanAll("observations", r.Observations, MaxResultObservations, where.cleaner(s))
	if err != nil {
		return QuotaResult{}, err
	}
	if slices.ContainsFunc(list, func(o meter.Observation) bool { return !s.timely(o) }) { // there is nothing beside it to save, and somebody asks again
		return QuotaResult{}, fmt.Errorf("%w: a reading of a time that has yet to come", ErrResult)
	}
	out := QuotaResult{Subject: s.ref("subject_ref", r.Subject), Observations: list, Code: r.Code, RetryAfter: r.RetryAfter}
	if err := out.Validate(); err != nil {
		return QuotaResult{}, err
	}
	return out, nil
}

// SourceUsage is usage that was handed over for one profile without a request.
type SourceUsage struct {
	Client  string
	Profile string
	Result  UsageResult
}

// Verify checks usage that was cleaned earlier and lay in a file since. It
// accepts only the form in which the sanitizer leaves it, and gives it back
// without the readings that the clock of now says are yet to come.
func (s Sanitizer) Verify(u SourceUsage) (SourceUsage, error) {
	if err := s.verify(u); err != nil {
		return SourceUsage{}, err
	}
	u.Result = s.withoutFuture(u.Result)
	return u, nil
}

func (s Sanitizer) verify(u SourceUsage) error {
	if !s.clients[u.Client] || !plainRef.MatchString(u.Profile) || u.Result.Mode != ModeIncremental {
		return fmt.Errorf("%w: client", ErrResult)
	}
	return cmp.Or(
		checkAll("events", u.Result.Events, MaxResultEvents, func(e meter.Event) bool { return s.cleanEvent(u, e) }),
		checkAll("rejections", u.Result.Rejections, MaxResultRejections, u.cleanRejection),
		checkAll("observations", u.Result.Observations, MaxResultObservations, func(o meter.Observation) bool { return s.cleanObservation(u, o) }),
		u.Result.Validate(),
	)
}

func digested(ref string) bool { return ref == "" || digest.MatchString(ref) }

func (s Sanitizer) cleanEvent(u SourceUsage, e meter.Event) bool {
	raw, own := strings.CutPrefix(e.ID, s.eventPrefix(u.Client, u.Profile))
	return own && plainEventID(raw) && e.Client == u.Client && e.Profile == u.Profile && labelled(e) && nameless(e) && unlinked(e) && validUsage(e)
}

func labelled(e meter.Event) bool {
	return e.Model != "" && cleanModel(e.Model) == e.Model && isName(e.Provider) && isName(e.Connection) && maybeName(e.Version)
}

// nameless reports a request that names no person and no folder.
func nameless(e meter.Event) bool {
	return digest.MatchString(e.Session) && digested(e.Account) && digested(e.Creator) && (e.Project == meter.Unknown || digest.MatchString(e.Project))
}

// unlinked reports a request without ties to others. A link would let it stand
// in for one of another client.
func unlinked(e meter.Event) bool {
	return e.Basis == basisAdapter && e.MirrorSession == "" && len(e.MirrorIDs) == 0 && !e.ExtraProfile && !e.AccountConflict && e.Line == 0
}

func (u SourceUsage) cleanRejection(v meter.LimitRejection) bool {
	return v.Client == u.Client && v.Profile == u.Profile && v.Origin == basisAdapter && digested(v.Session) && digested(v.Account) && maybeName(v.Period) && validRejection(v)
}

func (s Sanitizer) cleanObservation(u SourceUsage, o meter.Observation) bool {
	return o.Adapter == s.id && o.Origin == originUsage && o.Client == u.Client && o.Profile == u.Profile && s.subscriptions[o.Subscription] &&
		digest.MatchString(o.Account) && namedCleanly(o) && o.Valid()
}

func namedCleanly(o meter.Observation) bool {
	return isName(o.Pool) && maybeName(o.Period) && maybeName(o.ResetType) && cleanText(o.Label) == o.Label
}
