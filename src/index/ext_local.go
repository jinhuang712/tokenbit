package index

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

// The quotas that lie in files of this computer. Reading them asks nobody, so
// that they come with every turn of an adapter that is on.

const (
	maxLocalQuotas = 32 // of one adapter in one turn, each of which is a run of its own
	localTurnKey   = "ext_local_quota:"

	localQuotaSchema = `
CREATE TABLE IF NOT EXISTS ext_local_quota(adapter TEXT NOT NULL,client TEXT NOT NULL,profile TEXT NOT NULL,account TEXT NOT NULL,
 subscription TEXT NOT NULL,last_read INTEGER NOT NULL,last_error TEXT NOT NULL,PRIMARY KEY(adapter,client,profile,account,subscription));
`
)

// localQuotaReader is an adapter that reads quotas offline.
type localQuotaReader interface {
	ReadLocalQuota(ctx context.Context, req adapter.QuotaRequest) (adapter.QuotaResult, error)
}

var _ localQuotaReader = (*adapter.ExecAdapter)(nil)

// readLocalQuotas reads the quotas that the adapter has just offered, with the
// same reader, since only that knows the names behind the digests. One that
// fails holds up neither the others nor the usage.
func (s *Store) readLocalQuotas(ctx context.Context, reg adapter.RegisteredAdapter, reader extReader, offers []adapter.QuotaOffer) error {
	local, ok := reader.(localQuotaReader)
	if !ok || !reg.Manifest.Can(adapter.CapQuotaLocal) {
		return nil
	}
	last, err := s.lastLocalQuota(ctx, reg.ID)
	if err != nil {
		return err
	}
	var failed error
	for _, offer := range localTurn(offers, last) {
		answer, err := local.ReadLocalQuota(ctx, adapter.QuotaRequest{QuotaOffer: offer})
		if ctx.Err() != nil {
			return errors.Join(failed, ctx.Err())
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s of %s: %w", adapter.CapQuotaLocal, offer.Subscription, err))
			answer = adapter.QuotaResult{Code: extErrorCode(err)}
		} else {
			answer.Code = adapterCode(answer.Code) // its own word, not Tokenbit's
		}
		failed = errors.Join(failed, s.saveLocalQuota(ctx, reg, offer, answer))
	}
	return failed
}

// localTurn picks what one turn reads, each quota once. Of more than fit into it,
// those come first that follow the last one that was read, so that each of them
// has its turn.
func localTurn(offers []adapter.QuotaOffer, last string) []adapter.QuotaOffer {
	list := slices.Clone(offers)
	slices.SortFunc(list, func(a, b adapter.QuotaOffer) int { return cmp.Compare(offerKey(a), offerKey(b)) })
	list = slices.Compact(list)
	if len(list) <= maxLocalQuotas {
		return list
	}
	next := max(0, slices.IndexFunc(list, func(o adapter.QuotaOffer) bool { return offerKey(o) > last }))
	return slices.Concat(list[next:], list[:next])[:maxLocalQuotas]
}

func offerKey(o adapter.QuotaOffer) string {
	return strings.Join([]string{o.Subscription, o.Client, o.Profile, o.Account}, "|")
}

// lastLocalQuota is the quota with which the last turn ended, also if that was
// before a restart.
func (s *Store) lastLocalQuota(ctx context.Context, id string) (string, error) {
	var last string
	err := s.withReadTx(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT coalesce((SELECT value FROM metadata WHERE key=?),'')", localTurnKey+id).Scan(&last)
	})
	return last, err
}

// saveLocalQuota keeps what was read, and how that went. Nothing of an adapter
// counts that was turned off or replaced meanwhile.
func (s *Store) saveLocalQuota(ctx context.Context, reg adapter.RegisteredAdapter, offer adapter.QuotaOffer, answer adapter.QuotaResult) error {
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		if s.registered().ends(reg.ID, grantOf(reg)) != "" {
			return nil
		}
		src := extSource{reg.ID, offer.Client, offer.Profile}
		if err := writeObservations(ctx, tx, src.windows(), answer.Observations); err != nil {
			return err
		}
		read, code := time.Now().UnixMilli(), answer.Code
		if len(answer.Observations) == 0 {
			read = 0
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO ext_local_quota VALUES(?,?,?,?,?,?,?)
 ON CONFLICT DO UPDATE SET last_read=max(last_read,excluded.last_read),last_error=excluded.last_error`,
			reg.ID, offer.Client, offer.Profile, offer.Account, offer.Subscription, read, code)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO metadata VALUES(?,?)", localTurnKey+reg.ID, offerKey(offer)); err != nil {
			return err
		}
		return bumpRevision(ctx, tx)
	})
}

// LocalQuotaState is how reading one quota offline is going.
type LocalQuotaState struct {
	Client       string    `json:"client"`
	Profile      string    `json:"profile"`
	Account      string    `json:"account"`
	Subscription string    `json:"subscription"`
	LastRead     time.Time `json:"last_read,omitzero"`
	LastError    string    `json:"last_error,omitempty"`
}

// localQuotaStates lists those that the adapter still offers. An index that an
// older version wrote has no such table yet.
func localQuotaStates(ctx context.Context, tx *sql.Tx, look extDiscoveryRow) ([]LocalQuotaState, error) {
	rows, err := tx.QueryContext(ctx, "SELECT client,profile,account,subscription,last_read,last_error FROM ext_local_quota WHERE adapter=? ORDER BY subscription,client,profile,account", look.adapter)
	if isMissingTableError(err, "ext_local_quota") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []LocalQuotaState
	for rows.Next() {
		var one LocalQuotaState
		var read int64
		if err := rows.Scan(&one.Client, &one.Profile, &one.Account, &one.Subscription, &read, &one.LastError); err != nil {
			return nil, err
		}
		one.LastRead = stampOf(read)
		if slices.Contains(look.found.Offers, adapter.QuotaOffer{Subscription: one.Subscription, Client: one.Client, Profile: one.Profile, Account: one.Account}) {
			out = append(out, one)
		}
	}
	return out, rows.Err()
}
