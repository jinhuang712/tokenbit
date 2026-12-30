package cli

import (
	"context"
	"slices"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

type scanRow struct {
	Adapter       string                        `json:"adapter"`
	OK            bool                          `json:"ok"`
	Error         string                        `json:"error,omitempty"`
	Discovered    adapter.DiscoveryCounts       `json:"discovered"`
	Profiles      []adapter.ProfileDiscovery    `json:"profiles"`
	Connections   []adapter.ConnectionDiscovery `json:"connections"`
	Subscriptions []adapter.SubscriptionHint    `json:"subscriptions"`
	QuotaOffers   []adapter.QuotaOffer          `json:"quota_offers"`
}

// scanAdapters looks right away, offline, and asks the app to do the same.
func scanAdapters(ctx context.Context, _ string, raw adapterFlags) (map[string]any, error) {
	return withDataDir(func(dataDir string) (map[string]any, error) {
		list, err := scannable(dataDir, raw.id)
		if err != nil {
			return nil, err
		}
		rows, err := scanEach(ctx, list)
		if err != nil {
			return nil, err
		}
		failed := slices.ContainsFunc(rows, func(row scanRow) bool { return !row.OK })
		if len(list) > 0 {
			err = adapter.QueueScan(dataDir, raw.id)
		}
		return map[string]any{"ok": !failed, "scanned": rows, "queued": len(list) > 0}, err
	})
}

func scanEach(ctx context.Context, list []adapter.RegisteredAdapter) ([]scanRow, error) {
	rows := make([]scanRow, 0, len(list))
	for _, reg := range list {
		row := scanOne(ctx, reg)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func scannable(dataDir, id string) ([]adapter.RegisteredAdapter, error) {
	if id != "" {
		reg, err := enabledAdapter(dataDir, id)
		return []adapter.RegisteredAdapter{reg}, err
	}
	list, err := adapter.ReadRegistry(dataDir)
	var on []adapter.RegisteredAdapter
	for _, reg := range list {
		if reg.Enabled {
			on = append(on, reg)
		}
	}
	return on, err
}

func scanOne(ctx context.Context, reg adapter.RegisteredAdapter) scanRow {
	found, err := adapter.NewExecAdapter(reg).Discover(ctx)
	row := scanRow{
		Adapter: reg.ID, OK: err == nil, Discovered: found.Count(), Profiles: orEmpty(found.Profiles), Connections: orEmpty(found.Connections),
		Subscriptions: orEmpty(found.Hints), QuotaOffers: orEmpty(found.Offers),
	}
	if err != nil {
		row.Error = adapter.ErrorCode(err)
	}
	return row
}
