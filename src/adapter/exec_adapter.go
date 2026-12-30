package adapter

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// ExecAdapter speaks to a registered adapter through its program. Every answer
// passes the sanitizer before anybody sees it.
type ExecAdapter struct {
	reg    RegisteredAdapter
	clean  Sanitizer
	mu     sync.Mutex
	stands map[string]string // what the adapter itself calls what has a digest here
}

var (
	_ Discoverer  = (*ExecAdapter)(nil)
	_ UsageReader = (*ExecAdapter)(nil)
	_ QuotaReader = (*ExecAdapter)(nil)
)

// NewExecAdapter prepares a registered adapter. It starts nothing.
func NewExecAdapter(reg RegisteredAdapter) *ExecAdapter {
	return &ExecAdapter{reg: reg, clean: NewSanitizer(reg.Manifest), stands: map[string]string{}}
}

// Registered is the entry of the registry that the adapter was made from.
func (a *ExecAdapter) Registered() RegisteredAdapter { return a.reg }

// Descriptor names what the adapter reads, as its manifest does.
func (a *ExecAdapter) Descriptor() meter.Catalog { return a.reg.Manifest.Catalog() }

// Discover has the adapter look, offline, at what there is on this computer.
func (a *ExecAdapter) Discover(ctx context.Context) (DiscoveryResult, error) {
	data, err := a.ask(ctx, CapDiscover, wireRequest{})
	if err != nil {
		return DiscoveryResult{}, err
	}
	raw, err := decodeDiscovery(a.reg.Manifest, data)
	if err != nil {
		return DiscoveryResult{}, err
	}
	out, err := a.clean.Discovery(raw)
	if err == nil {
		a.remember(raw)
	}
	return out, err
}

// ReadUsage has the adapter read, offline, the requests of a profile.
func (a *ExecAdapter) ReadUsage(ctx context.Context, req UsageRequest) (UsageResult, error) {
	data, err := a.ask(ctx, CapUsage, wireRequest{
		Client: a.local(req.Client), Profile: a.called("profile", req.Profile), Cursor: &req.Cursor, SnapshotID: req.SnapshotID, MaxEvents: MaxResultEvents,
	})
	if err != nil {
		return UsageResult{}, err
	}
	raw, err := decodeUsage(a.reg.Manifest, data)
	if err != nil {
		return UsageResult{}, err
	}
	return a.clean.Usage(req, raw)
}

// ReadQuota asks a service for a quota, online. The owner has to allow each
// one, so that nothing here calls it by itself.
func (a *ExecAdapter) ReadQuota(ctx context.Context, req QuotaRequest) (QuotaResult, error) {
	return a.quota(ctx, CapQuotaActive, req)
}

// ReadLocalQuota reads a quota from what lies on this computer, offline.
func (a *ExecAdapter) ReadLocalQuota(ctx context.Context, req QuotaRequest) (QuotaResult, error) {
	return a.quota(ctx, CapQuotaLocal, req)
}

func (a *ExecAdapter) quota(ctx context.Context, op string, req QuotaRequest) (QuotaResult, error) {
	wire := wireRequest{Client: a.local(req.Client), Subscription: a.local(req.Subscription), Profile: a.called("profile", req.Profile), AccountRef: a.called("account", req.Account)}
	if meter.BuiltInClient(req.Client) {
		wire.Client, wire.BuiltinClient = "", req.Client
	}
	if req.Account == a.clean.unnamed(req.Client, req.Profile) {
		wire.AccountRef = ""
	}
	data, err := a.ask(ctx, op, wire)
	if err != nil {
		return QuotaResult{}, err
	}
	raw, err := decodeQuota(a.reg.Manifest, data)
	if err != nil {
		return QuotaResult{}, err
	}
	return a.clean.Quota(req, raw)
}

func (a *ExecAdapter) ask(ctx context.Context, op string, req wireRequest) ([]byte, error) {
	scopes, err := a.reg.Manifest.ResolveReadScopes()
	if err != nil {
		return nil, ErrStart
	}
	req.Protocol, req.Op, req.Adapter, req.ReadScopes = ProtocolVersion, op, a.reg.ID, scopes
	input, err := json.Marshal(req)
	if err != nil {
		return nil, ErrStart
	}
	return execute(ctx, a.reg, op, append(input, '\n'))
}

// local is the name of a client or a subscription in the manifest.
func (a *ExecAdapter) local(id string) string {
	return strings.TrimPrefix(id, "ext."+a.reg.ID+".")
}

// remember keeps the names of the last look in memory only, since the adapter
// knows its profiles by nothing else.
func (a *ExecAdapter) remember(raw DiscoveryResult) {
	stands := map[string]string{}
	keep := func(profile, account string) {
		stands["profile|"+a.clean.profile(profile)] = profile
		stands["account|"+a.clean.account(account)] = account
	}
	for _, p := range raw.Profiles {
		keep(p.Profile, "")
	}
	for _, o := range raw.Offers {
		keep(o.Profile, o.Account)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stands = stands
}

func (a *ExecAdapter) called(kind, name string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if raw, ok := a.stands[kind+"|"+name]; ok {
		return raw
	}
	return name
}
