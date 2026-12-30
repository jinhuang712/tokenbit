package index

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// The quotas that an adapter is asked for, each only after its owner turned that
// check on. They take their turns in the loop of the built-in ones.

const (
	codeDisabled  = "disabled"
	codeInactive  = "profile_inactive"
	codePartial   = "partial_response"
	codeChanged   = "account_changed"
	codeNoSubject = "identity_unavailable"
	codeFailed    = "provider_error"
)

// extQuotaFetch asks an adapter for the quota that a consent is for.
type extQuotaFetch func(ctx context.Context, src quota.Source, grant string) quota.Result

// quotaAsker is an adapter that knows which quotas there are, and what is left.
type quotaAsker interface {
	localQuotaReader
	Discover(ctx context.Context) (adapter.DiscoveryResult, error)
	ReadQuota(ctx context.Context, req adapter.QuotaRequest) (adapter.QuotaResult, error)
}

// askAdapter runs the adapter that the owner allowed, and nothing that took its
// place since.
func (s *Store) askAdapter(ctx context.Context, src quota.Source, grant string) quota.Result {
	reg, code := s.granted(src, grant)
	if code != "" {
		return quota.Result{Code: code}
	}
	if err := adapter.VerifyDigest(reg); err != nil {
		return adapterFailure(err)
	}
	return s.askOffer(ctx, adapter.NewExecAdapter(reg), src, grant)
}

// askOffer has an adapter look for the login first. That and the folder go by the
// names that the adapter gives them now, which stay in memory. A consent that
// ended during the look keeps the adapter from going online.
func (s *Store) askOffer(ctx context.Context, a quotaAsker, src quota.Source, grant string) quota.Result {
	found, err := a.Discover(ctx)
	if err != nil {
		return adapterFailure(err)
	}
	offer, code := offered(found.Offers, src)
	if code != "" {
		return quota.Result{Code: code}
	}
	reg, code := s.granted(src, grant)
	if code != "" {
		return quota.Result{Code: code}
	}
	read := a.ReadQuota
	if quotaOperation(reg.Manifest) == adapter.CapQuotaLocal {
		read = a.ReadLocalQuota
	}
	answer, err := read(ctx, adapter.QuotaRequest{QuotaOffer: offer})
	if err != nil {
		return adapterFailure(err)
	}
	return adapterResult(src, answer)
}

// offered finds what the adapter offers for a source now. Another login in its
// place is not what the owner allowed.
func offered(offers []adapter.QuotaOffer, src quota.Source) (adapter.QuotaOffer, string) {
	want := adapter.QuotaOffer{Subscription: src.Subscription, Client: src.Client, Profile: src.Profile, Account: src.Account}
	if slices.Contains(offers, want) {
		return want, ""
	}
	if slices.ContainsFunc(offers, func(o adapter.QuotaOffer) bool {
		o.Account = want.Account
		return o == want
	}) {
		return want, codeChanged
	}
	return want, codeInactive
}

func adapterFailure(err error) quota.Result {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return quota.Result{Code: "timeout"}
	case errors.Is(err, context.Canceled):
		return quota.Result{Code: "canceled"}
	}
	return quota.Result{Code: adapter.ErrorCode(err)}
}

func adapterResult(src quota.Source, answer adapter.QuotaResult) quota.Result {
	out := quota.Result{Subject: answer.Subject, Code: adapterCode(answer.Code), RetryAfter: answer.RetryAfter}
	for _, o := range answer.Observations {
		o.Origin = src.Origin()
		out.Observations = append(out.Observations, o)
		if sample, ok := o.ToSample(); ok {
			out.Samples = append(out.Samples, sample)
		}
	}
	if out.Code != "" && len(out.Observations) > 0 {
		out.Code = codePartial // a failure would have none
	}
	return out
}

// adapterCode keeps an adapter from speaking for Tokenbit: these codes tell how
// a consent, a query or a built-in login is doing.
func adapterCode(code string) string {
	own := []string{"ok", "local", "pending", "disabled", "refresh_disabled", codeInactive, codeChanged, codeNoSubject, "credential_changed", "duplicate_credential", adapter.ErrRegistry.Error()}
	begins := func(prefix string) bool { return strings.HasPrefix(code, prefix) }
	if quota.Revokes(code) || slices.Contains(own, code) || slices.ContainsFunc([]string{"adapter_", "go_", "relay_", "claude_cache_"}, begins) {
		return codeFailed
	}
	return code
}

// sameSubject keeps the readings of another login out of those before. It
// reports whether what is on record is of an earlier login, and has to go.
func (slot *quotaSlot) sameSubject(res quota.Result) (quota.Result, bool) {
	if !slot.Renew && slot.Pin != "" && res.Subject != "" && res.Subject != slot.Pin {
		return quota.Result{Code: codeChanged}, false
	}
	switch {
	case len(res.Observations) == 0:
		return res, false
	case slot.Renew || slot.Pin == "":
		another := slot.Another || slot.Pin != "" && slot.Pin != res.Subject
		slot.Pin, slot.Renew, slot.Another = res.Subject, false, false
		return res, another
	case slot.Pin == res.Subject:
		return res, false
	case res.Subject == "":
		return quota.Result{Code: codeNoSubject}, false
	}
	return quota.Result{Code: codeChanged}, false
}

// finishAdapter takes the answer of an adapter, if it may still be asked.
func (r *quotaRunner) finishAdapter(ctx context.Context, slot *quotaSlot, res quota.Result) error {
	if code := r.store.ended(slot.quotaBinding, res.Code); code != "" {
		return r.revoke(ctx, slot, code)
	}
	before := slot.quotaBinding
	res, another := slot.sameSubject(res)
	if res.Code == codeChanged {
		return r.suspend(ctx, slot)
	}
	slot.Record(time.Now().UTC(), res)
	ended, err := r.store.saveAnswer(ctx, extAnswer{slot.quotaBinding, res.Observations, another})
	if err != nil {
		return err
	}
	if quota.Revokes(ended) {
		slot.quotaBinding = before
		return r.revoke(ctx, slot, ended)
	}
	if ended != "" {
		slot.quotaBinding = before
		slot.Record(time.Now().UTC(), quota.Result{Code: ended})
		if err := r.store.saveQuota(ctx, slot.quotaBinding, nil); err != nil {
			return err
		}
	}
	r.refresh.answered(slot)
	r.notify()
	return nil
}

// ended says what ended a consent while its adapter was at work, or nothing. The
// registry goes before what the run came to: the files of an adapter that was
// removed are gone, which looks like other files to whoever runs it.
func (s *Store) ended(b quotaBinding, code string) string {
	view := s.registered()
	if now := view.ends(b.Adapter, b.Grant); quota.Revokes(now) {
		return now
	}
	if view.known && !quota.Revokes(code) {
		code = digestCode(view.entries[b.Adapter], map[string]string{})
	}
	if quota.Revokes(code) {
		return code
	}
	return ""
}

// revoke ends a consent and says why. What was read stays.
func (r *quotaRunner) revoke(ctx context.Context, slot *quotaSlot, code string) error {
	r.end(slot, code)
	work, cancel := outlasting(ctx, pressGrace)
	defer cancel()
	return r.keep(work, slot)
}

// suspend ends a consent that was for another login. Nobody is asked about the one
// that is there now until the owner agrees to that.
func (r *quotaRunner) suspend(ctx context.Context, slot *quotaSlot) error {
	slot.Code, slot.LastAttempt = codeChanged, time.Now().UTC()
	slot.Pin, slot.Renew, slot.Another = "", false, true
	return r.revoke(ctx, slot, codeChanged)
}

// recheckGrants ends each consent whose adapter is off, gone or changed.
func (r *quotaRunner) recheckGrants(ctx context.Context) error {
	view, digests := r.store.registered(), map[string]string{}
	var ended []*quotaSlot
	for _, slot := range r.slots {
		if slot.Adapter == "" || !slot.Enabled {
			continue
		}
		code := view.ends(slot.Adapter, slot.Grant)
		if code == "" {
			code = digestCode(view.entries[slot.Adapter], digests)
		}
		if quota.Revokes(code) {
			r.end(slot, code)
			ended = append(ended, slot)
		}
	}
	work, cancel := outlasting(ctx, pressGrace)
	defer cancel()
	return r.keep(work, ended...)
}

// digestCode looks at the bytes of an adapter once for all of its quotas.
func digestCode(reg adapter.RegisteredAdapter, known map[string]string) string {
	code, seen := known[reg.ID]
	if !seen {
		if err := adapter.VerifyDigest(reg); err != nil {
			code = adapter.ErrorCode(err)
		}
		known[reg.ID] = code
	}
	return code
}

// extAnswer is what an adapter answered, with the state of its check from then on.
type extAnswer struct {
	quotaBinding
	readings []meter.Observation
	another  bool // it is of another login than what is on record
}

// saveAnswer keeps an answer, or says why nobody wants it anymore. The registry
// is read with the index already locked, so that nothing comes between the two.
func (s *Store) saveAnswer(ctx context.Context, a extAnswer) (ended string, err error) {
	err = s.withWriteTx(ctx, func(tx *sql.Tx) error {
		if ended = s.registered().ends(a.Adapter, a.Grant); ended != "" {
			return nil
		}
		return a.write(ctx, tx)
	})
	return ended, err
}

func (a extAnswer) write(ctx context.Context, tx *sql.Tx) error {
	if a.another {
		if err := forgetReadings(ctx, tx, a.Source); err != nil {
			return err
		}
	}
	if err := writeBinding(ctx, tx, a.quotaBinding); err != nil {
		return err
	}
	if err := writeObservations(ctx, tx, a.file(), a.readings); err != nil {
		return err
	}
	return bumpRevision(ctx, tx)
}

// forgetReadings drops what an earlier login was told, which may have been of
// another person.
func forgetReadings(ctx context.Context, tx *sql.Tx, src quota.Source) error {
	_, windows := tx.ExecContext(ctx, "DELETE FROM windows WHERE file=?", quotaFile(src))
	_, others := tx.ExecContext(ctx, `DELETE FROM ext_observations WHERE adapter=? AND client=? AND profile=? AND account=? AND subscription=? AND json_extract(data,'$.origin')=?`,
		src.Adapter, src.Client, src.Profile, src.Account, src.Subscription, src.Origin())
	return cmp.Or(windows, others)
}
