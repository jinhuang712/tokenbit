package index

import (
	"slices"

	"github.com/jinhuang712/tokenbit/src/quota"
)

// QuotaOfferView is a quota that an adapter can be asked for. That asks nobody:
// only the owner turns the check on. Folders and accounts are digests, or names
// that say nothing about a person.
type QuotaOfferView struct {
	Adapter       string `json:"adapter"`
	Client        string `json:"client"`
	Profile       string `json:"profile"`
	Account       string `json:"account"`
	Subscription  string `json:"subscription"`
	LocalOnly     bool   `json:"local_only"` // it lies in a file, and nobody is asked online
	Enabled       bool   `json:"enabled"`    // the owner turned the check on
	Available     bool   `json:"available"`  // the check could be turned on now
	BlockedReason string `json:"blocked_reason,omitempty"`
	Grant         string `json:"-"` // the adapter that offers it as it is now, see grantOf
}

// Source is what turning the check on allows.
func (v QuotaOfferView) Source() quota.Source {
	return quota.Source{Adapter: v.Adapter, Client: v.Client, Profile: v.Profile, Account: v.Account, Subscription: v.Subscription}
}

// TurnOn is what turning the check on asks for: this quota, from the adapter that
// the owner sees, in the way that it says.
func (v QuotaOfferView) TurnOn() QuotaAction {
	return QuotaAction{Source: v.Source(), Enable: true, Grant: v.Grant, LocalOnly: v.LocalOnly}
}

// offerQuotas lists what the adapters offered at their last look, with those that
// cannot be asked now, and why.
func (r *Report) offerQuotas(off []string) {
	on := map[string]bool{}
	for _, state := range r.Quota {
		on[state.ID()] = state.Enabled
	}
	for _, look := range r.looks {
		grant, ok := r.offerGrant(look)
		if !ok {
			continue
		}
		r.appendLookOffers(look, grant, off, on)
	}
}

func (r *Report) offerGrant(look extDiscoveryRow) (string, bool) {
	reg, ok := r.exts.entries[look.adapter]
	if !ok {
		return "", false
	}
	current := grantOf(reg)
	if look.grant == current {
		return current, true
	}
	sameInstall := look.install != "" && look.install == installOf(reg)
	if sameInstall && r.exts.blocks(look.adapter) != "" {
		return "", true
	}
	return "", false
}

func (r *Report) appendLookOffers(look extDiscoveryRow, grant string, off []string, on map[string]bool) {
	for i, o := range look.found.Offers {
		one := QuotaOfferView{
			Adapter: look.adapter, Client: o.Client, Profile: o.Profile, Account: o.Account, Subscription: o.Subscription,
			LocalOnly: r.exts.localOnly(look.adapter), BlockedReason: r.blocksOffer(look, o.Client, off), Grant: grant,
		}
		if !one.Source().Valid() || slices.Contains(look.found.Offers[:i], o) {
			continue
		}
		one.Enabled, one.Available = on[one.Source().ID()], one.BlockedReason == ""
		r.QuotaOffers = append(r.QuotaOffers, one)
	}
}

// blocksOffer says why nothing would come of turning a check on.
func (r *Report) blocksOffer(look extDiscoveryRow, client string, off []string) string {
	if code := r.exts.blocks(look.adapter); code != "" {
		return code
	}
	if slices.Contains(off, client) {
		return codeInactive
	}
	return look.code
}
