package index

import (
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// The owner lets one quota be asked with the adapter as it is at that moment.
// That consent ends with anything that happens to the adapter. Turning it off
// and on again brings the adapter back, and never the consent.

// extView is what the registry says of the adapters at one moment.
type extView struct {
	known   bool              // somebody could read it
	status  map[string]string // of each adapter, as in adapterStatus
	entries map[string]adapter.RegisteredAdapter
}

func viewOf(all adapter.Registry) extView {
	v := extView{known: true, status: adapterStatus(all), entries: map[string]adapter.RegisteredAdapter{}}
	for _, reg := range all.Adapters {
		v.entries[reg.ID] = reg
	}
	return v
}

// registered reads the registry. Where that fails, the index has to do.
func (s *Store) registered() extView {
	all, err := adapter.LoadRegistry(s.dir)
	if err != nil {
		return extView{}
	}
	return viewOf(all)
}

// gone reports an adapter that was removed, as far as anybody can tell.
func (v extView) gone(id string) bool { return v.known && v.status[id] == "" }

// asks is what an adapter is asked for a quota with, or nothing.
func (v extView) asks(id string) string { return quotaOperation(v.entries[id].Manifest) }

// localOnly reports an adapter that reads files for a quota, and asks nobody.
func (v extView) localOnly(id string) bool { return v.asks(id) == adapter.CapQuotaLocal }

// quotaOperation goes online where the adapter can. One that only reads files
// is asked for those, as often as any other.
func quotaOperation(m adapter.Manifest) string {
	for _, op := range []string{adapter.CapQuotaActive, adapter.CapQuotaLocal} {
		if m.Can(op) {
			return op
		}
	}
	return ""
}

// blocks says why an adapter cannot be asked at all, or nothing.
func (v extView) blocks(id string) string {
	switch {
	case !v.known:
		return adapter.ErrRegistry.Error()
	case v.status[id] == "":
		return quota.AdapterRemoved
	case v.status[id] != extReady:
		return quota.AdapterDisabled
	case v.asks(id) == "":
		return quota.AdapterCannot
	}
	return ""
}

// ends says why a consent no longer holds, or nothing. One for an earlier entry
// of the registry ended when that was turned off or replaced.
func (v extView) ends(id, grant string) string {
	if code := v.blocks(id); code != "" {
		return code
	}
	if grant != grantOf(v.entries[id]) {
		return quota.AdapterDisabled
	}
	return ""
}

// grantOf is the same for as long as an adapter stays on with the same bytes.
func grantOf(reg adapter.RegisteredAdapter) string {
	at := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	return meter.Hash(strings.Join([]string{"grant", reg.ID, reg.BinarySHA256, reg.ManifestSHA256, at(reg.AddedAt), at(reg.EnabledAt)}, "|"))
}

// installOf identifies one added version of an adapter, whether it is currently
// on or off. Replacing the adapter changes it.
func installOf(reg adapter.RegisteredAdapter) string {
	return meter.Hash(strings.Join([]string{"install", reg.ID, reg.BinarySHA256, reg.ManifestSHA256, reg.AddedAt.UTC().Format(time.RFC3339Nano)}, "|"))
}

// consents is what the owner can agree to at one moment, whatever number of
// logins that is for.
type consents struct {
	view    extView
	digests map[string]string // of each adapter that somebody asked about
}

func (s *Store) consents() consents {
	return consents{view: s.registered(), digests: map[string]string{}}
}

// to is what the owner agrees to by turning a check on, or why there is nothing
// to agree to. The adapter has to be the very one that the page showed: another
// one may have taken its place since, and could go online where the first one
// only read files.
func (c consents) to(action QuotaAction) (grant, code string) {
	id := action.Source.Adapter
	if code = c.view.blocks(id); code != "" {
		return "", code
	}
	reg := c.view.entries[id]
	if code = digestCode(reg, c.digests); code != "" {
		return "", code
	}
	grant = grantOf(reg)
	if action.Grant != grant || action.LocalOnly != c.view.localOnly(id) {
		return "", quota.AdapterReplaced
	}
	return grant, ""
}

// granted finds the adapter that a consent is for. It fails for a client that
// its owner turned off, which ends no consent.
func (s *Store) granted(src quota.Source, grant string) (adapter.RegisteredAdapter, string) {
	view := s.registered()
	if code := view.ends(src.Adapter, grant); code != "" {
		return adapter.RegisteredAdapter{}, code
	}
	prefs, err := meter.ReadPreferences(s.dir)
	if err != nil || slices.Contains(prefs.Disabled, src.Client) {
		return adapter.RegisteredAdapter{}, codeInactive
	}
	return view.entries[src.Adapter], ""
}

// tellQuotas has the loop of the quotas look at every consent again. It never
// waits for that loop, which may not be running.
func (s *Store) tellQuotas() {
	select {
	case s.adapterNews <- struct{}{}:
	default:
	}
}
