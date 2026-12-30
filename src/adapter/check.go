package adapter

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
)

// CheckStep is one thing that was tried with an adapter.
type CheckStep struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped,omitempty"`
	Code    string `json:"code,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// DiscoveryCounts says how much an adapter found.
type DiscoveryCounts struct {
	Profiles    int `json:"profiles"`
	Connections int `json:"connections"`
	Hints       int `json:"subscription_hints"`
	Offers      int `json:"quota_offers"`
	WatchPaths  int `json:"watch_paths,omitempty"`
}

// Count says how much there is of each kind.
func (r DiscoveryResult) Count() DiscoveryCounts {
	return DiscoveryCounts{len(r.Profiles), len(r.Connections), len(r.Hints), len(r.Offers), len(r.WatchPaths)}
}

// UsageCounts says how much usage one answer held.
type UsageCounts struct {
	Client       string         `json:"client"`
	Mode         string         `json:"mode"`
	Events       int            `json:"events"`
	Rejections   int            `json:"rejections"`
	Observations int            `json:"observations"`
	Gaps         map[string]int `json:"gaps,omitempty"`
	Complete     bool           `json:"complete"`
}

// QuotaCounts says what one answer about a quota in files held.
type QuotaCounts struct {
	Client       string `json:"client"`
	Subscription string `json:"subscription"`
	Status       string `json:"status"`
	Observations int    `json:"observations"`
}

// CheckReport is what trying an adapter showed.
type CheckReport struct {
	OK         bool             `json:"ok"`
	Adapter    string           `json:"adapter,omitempty"`
	Version    string           `json:"version,omitempty"`
	Isolation  Isolation        `json:"isolation"`
	Steps      []CheckStep      `json:"steps"`
	Discovered *DiscoveryCounts `json:"discovered,omitempty"`
	Usage      []UsageCounts    `json:"usage,omitempty"`
	LocalQuota []QuotaCounts    `json:"local_quota,omitempty"`
}

func (r *CheckReport) step(name string, err error) bool {
	one := CheckStep{Name: name, OK: err == nil}
	if err != nil {
		one.Code, one.Detail = ErrorCode(err), err.Error()
		r.OK = false
	}
	r.Steps = append(r.Steps, one)
	return one.OK
}

func (r *CheckReport) skip(name, why string) {
	r.Steps = append(r.Steps, CheckStep{Name: name, OK: true, Skipped: true, Detail: why})
}

// Check tries the adapter in a folder without adding it: its manifest, its
// program and, offline, what it finds and reads. It never asks anybody online.
func Check(ctx context.Context, dir string) CheckReport {
	r := CheckReport{OK: true, Isolation: SystemIsolation(), Steps: []CheckStep{}}
	dir, err := filepath.Abs(dir)
	if err == nil {
		var m Manifest
		m, _, err = ReadManifest(dir)
		r.Adapter, r.Version = m.ID, m.Version
	}
	if !r.step("manifest", err) {
		return r
	}
	reg, err := pin(dir, Linked)
	if !r.step("entrypoint", err) {
		return r
	}
	a := NewExecAdapter(reg)
	if !reg.Manifest.Can(CapDiscover) {
		r.skip(CapDiscover, "the manifest does not have it")
		return r
	}
	found, err := a.Discover(ctx)
	if !r.step(CapDiscover, err) {
		return r
	}
	counts := found.Count()
	r.Discovered = &counts
	r.checkUsage(ctx, a, found.Profiles)
	r.checkLocalQuota(ctx, a, found.Offers)
	return r
}

// checkLocalQuota reads one quota of each subscription from the files of this
// computer, if the adapter does that at all.
func (r *CheckReport) checkLocalQuota(ctx context.Context, a *ExecAdapter, offers []QuotaOffer) {
	switch {
	case !a.reg.Manifest.Can(CapQuotaLocal):
		return
	case len(offers) == 0:
		r.skip(CapQuotaLocal, "no quota was offered on this computer")
		return
	}
	tried := map[string]bool{}
	for _, offer := range offers {
		if tried[offer.Subscription] {
			continue
		}
		tried[offer.Subscription] = true
		got, err := a.ReadLocalQuota(ctx, QuotaRequest{offer})
		if err != nil {
			err = fmt.Errorf("%w (%s)", err, offer.Subscription)
		}
		if r.step(CapQuotaLocal, err) {
			r.LocalQuota = append(r.LocalQuota, QuotaCounts{offer.Client, offer.Subscription, cmp.Or(got.Code, "ok"), len(got.Observations)})
		}
	}
}

// checkUsage reads the beginning of one profile of each client.
func (r *CheckReport) checkUsage(ctx context.Context, a *ExecAdapter, profiles []ProfileDiscovery) {
	switch {
	case !a.reg.Manifest.Can(CapUsage):
		r.skip(CapUsage, "the manifest does not have it")
		return
	case len(profiles) == 0:
		r.skip(CapUsage, "no profile was found on this computer")
		return
	}
	tried := map[string]bool{}
	for _, p := range profiles {
		if tried[p.Client] {
			continue
		}
		tried[p.Client] = true
		got, err := a.ReadUsage(ctx, UsageRequest{Client: p.Client, Profile: p.Profile})
		if err != nil {
			err = fmt.Errorf("%w (%s)", err, p.Client)
		}
		if r.step(CapUsage, err) {
			r.Usage = append(r.Usage, UsageCounts{p.Client, got.Mode, len(got.Events), len(got.Rejections), len(got.Observations), got.Gaps, got.Complete})
		}
	}
}
