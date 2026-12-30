package cli

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/index"
)

type doctorRow struct {
	ID           string              `json:"id"`
	Registered   bool                `json:"registered"`
	Enabled      bool                `json:"enabled"`
	Version      string              `json:"version,omitempty"`
	Digest       string              `json:"digest,omitempty"` // ok, or why it is not
	Capabilities []string            `json:"capabilities,omitempty"`
	Index        *index.AdapterState `json:"index,omitempty"` // null while the app has not looked
}

// doctorAdapters tells how each adapter is doing without running one.
func doctorAdapters(ctx context.Context, id string, _ adapterFlags) (map[string]any, error) {
	return withDataDir(func(dataDir string) (map[string]any, error) {
		all, err := adapter.LoadRegistry(dataDir)
		if err != nil {
			return nil, err
		}
		states, indexed, err := adapterStates(ctx, dataDir)
		if err != nil {
			return nil, err
		}
		rows := onlyAdapter(doctorRows(all, states), id)
		if id != "" && len(rows) == 0 {
			return nil, adapter.ErrUnknownAdapter
		}
		pending, err := adapter.InboxFiles(dataDir)
		return map[string]any{"adapters": rows, "isolation": adapter.SystemIsolation(), "indexed": indexed, "inbox_pending": len(pending)}, err
	})
}

// doctorRows lists the adapters that are registered, then the entries that are
// damaged, then those that were removed while their usage is still here.
func doctorRows(all adapter.Registry, states map[string]*index.AdapterState) []doctorRow {
	rows := []doctorRow{}
	for _, reg := range all.Adapters {
		row := doctorRow{ID: reg.ID, Registered: true, Enabled: reg.Enabled, Version: reg.Version, Digest: "ok", Capabilities: reg.Capabilities, Index: states[reg.ID]}
		if err := adapter.VerifyDigest(reg); err != nil {
			row.Digest = adapter.ErrorCode(err)
		}
		delete(states, reg.ID)
		rows = append(rows, row)
	}
	for _, id := range all.Broken {
		rows = append(rows, doctorRow{ID: id, Registered: true, Digest: adapter.ErrRegistry.Error(), Index: states[id]})
		delete(states, id)
	}
	for _, gone := range slices.Sorted(maps.Keys(states)) {
		rows = append(rows, doctorRow{ID: gone, Index: states[gone]})
	}
	return rows
}

func onlyAdapter(rows []doctorRow, id string) []doctorRow {
	out := []doctorRow{}
	for _, row := range rows {
		if id == "" || row.ID == id {
			out = append(out, row)
		}
	}
	return out
}

func adapterStates(ctx context.Context, dataDir string) (map[string]*index.AdapterState, bool, error) {
	out := map[string]*index.AdapterState{}
	db, err := index.Open(dataDir, false)
	if errors.Is(err, index.ErrNotIndexed) {
		return out, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = db.Close() }()
	list, err := db.AdapterStates(ctx)
	for i := range list {
		out[list[i].Adapter] = &list[i]
	}
	return out, true, err
}
