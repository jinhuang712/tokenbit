package adapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// A manifest says what an adapter outside of Tokenbit is and what it asks for.
// It is data: reading one never starts anything.

const (
	// ManifestFile is the name of the manifest in the folder of an adapter.
	ManifestFile = "manifest.json"
	// ProtocolVersion is the only version of the wire protocol so far.
	ProtocolVersion = 1

	maxManifestSize = 256 << 10
	maxEntryArgs    = 16
	maxEntryArg     = 256
	maxDescribed    = 64 // of each kind, so that all of them fit the catalog of the index
	maxReadScopes   = 32
	maxEnvAllow     = 16
	maxHosts        = 16
	maxVersionText  = 64
	maxAboutText    = 400
)

// What an adapter can be asked for.
const (
	CapDiscover    = "discover"     // what is on this computer
	CapUsage       = "usage"        // the requests of a profile
	CapQuotaLocal  = "quota.local"  // a quota that a file tells
	CapQuotaActive = "quota.active" // a quota that a service tells, online
)

var capabilities = []string{CapDiscover, CapUsage, CapQuotaLocal, CapQuotaActive}

// ErrManifest reports a manifest that breaks the rules. The reason names the
// part, and never repeats what is written there.
var ErrManifest = errors.New("invalid_manifest")

// Manifest describes an adapter, with IDs that are its own. Outside they are
// named after it: the client "app" of the adapter "acme" is ext.acme.app.
type Manifest struct {
	Protocol      int                    `json:"protocol"`
	ID            string                 `json:"id"`
	Version       string                 `json:"version"`
	Name          meter.LocalizedText    `json:"name"`
	Description   meter.LocalizedText    `json:"description,omitzero"`
	Entrypoint    []string               `json:"entrypoint"`
	Capabilities  []string               `json:"capabilities"`
	UsageModes    []string               `json:"usage_modes,omitempty"`
	Clients       []ManifestClient       `json:"clients,omitempty"`
	Providers     []ManifestProvider     `json:"providers,omitempty"`
	Subscriptions []ManifestSubscription `json:"subscriptions,omitempty"`
	Candidates    []ManifestCandidate    `json:"candidates,omitempty"`
	ReadScopes    []ReadScope            `json:"read_scopes,omitempty"`
	EnvAllow      []string               `json:"env_allow,omitempty"`
	Network       NetworkPolicy          `json:"network,omitzero"`
}

// ManifestClient is a tool whose usage the adapter reads.
type ManifestClient struct {
	ID        string              `json:"id"`
	Name      meter.LocalizedText `json:"name"`
	ShortName string              `json:"short_name,omitempty"`
	Icon      string              `json:"icon,omitempty"`
	Color     string              `json:"color,omitempty"`
}

// ManifestProvider is a service that answers requests.
type ManifestProvider struct {
	ID   string              `json:"id"`
	Name meter.LocalizedText `json:"name"`
	Icon string              `json:"icon,omitempty"`
}

// ManifestSubscription is a plan that the owner can pay for. QuotaClient is the
// client of the adapter whose login its quota is asked with.
type ManifestSubscription struct {
	ID          string              `json:"id"`
	Name        meter.LocalizedText `json:"name"`
	Icon        string              `json:"icon,omitempty"`
	Color       string              `json:"color,omitempty"`
	QuotaClient string              `json:"quota_client,omitempty"`
	QuotaWay    meter.LocalizedText `json:"quota_way,omitzero"`
	QuotaTip    meter.LocalizedText `json:"quota_tip,omitzero"`
}

// ManifestCandidate names the subscription that a connection usually belongs
// to: one of a client of the adapter, or one of a client that Tokenbit reads.
type ManifestCandidate struct {
	Client        string `json:"client,omitempty"`
	BuiltinClient string `json:"builtin_client,omitempty"`
	Connection    string `json:"connection,omitempty"`
	Subscription  string `json:"subscription"`
}

// ReadScope is a file or folder that the adapter reads, below a folder that
// every system has under another path.
type ReadScope struct {
	Root     string `json:"root"`
	Relative string `json:"relative"`
}

// NetworkPolicy names the hosts that the adapter asks, and what for.
type NetworkPolicy struct {
	Hosts   []string `json:"hosts,omitempty"`
	OnlyFor []string `json:"only_for,omitempty"`
}

// ReadManifest reads the manifest in the folder of an adapter.
func ReadManifest(dir string) (Manifest, []byte, error) {
	data, err := readBounded(filepath.Join(dir, ManifestFile), maxManifestSize)
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("%w: %s cannot be read", ErrManifest, ManifestFile)
	}
	m, err := DecodeManifest(data)
	return m, data, err
}

// DecodeManifest reads a manifest and checks every part of it.
func DecodeManifest(data []byte) (Manifest, error) {
	var m Manifest
	if len(data) > maxManifestSize {
		return m, fmt.Errorf("%w: too large", ErrManifest)
	}
	if err := decodeStrict(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("%w: %s", ErrManifest, jsonReason(err))
	}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// decodeStrict takes one JSON value without unknown fields and nothing after it.
func decodeStrict(data []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("more than one value")
	}
	return nil
}

// jsonReason tells what is wrong with a JSON text. It repeats nothing of it: the
// name of a field is as much the adapter's as its value.
func jsonReason(err error) string {
	if strings.HasPrefix(err.Error(), "json: unknown field ") {
		return "unknown field"
	}
	if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return "a field of the wrong type"
	}
	return "not valid JSON"
}

// readBounded reads a regular file that is no larger than it may be. No link
// leads it out of the folder.
func readBounded(name string, most int64) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	base := filepath.Base(name)
	info, err := root.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > most {
		return nil, errors.New("not_regular_file")
	}
	f, err := root.Open(base)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, most+1))
	if err == nil && int64(len(data)) > most {
		err = errors.New("too_large")
	}
	return data, err
}

func bad(part string) error { return fmt.Errorf("%w: %s", ErrManifest, part) }

// Validate checks every part of the manifest.
func (m Manifest) Validate() error {
	for _, check := range []func() error{m.checkIdentity, m.checkEntrypoint, m.checkCapabilities, m.checkCatalog, m.checkCandidates, m.checkAccess} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (m Manifest) checkIdentity() error {
	switch {
	case m.Protocol != ProtocolVersion:
		return bad("protocol must be 1")
	case !meter.ValidExtSegment(m.ID):
		return bad("id takes up to 32 of a-z, 0-9, _ and -")
	case !label(m.Version) || len(m.Version) > maxVersionText:
		return bad("version")
	case !named(m.Name):
		return bad("name")
	case !shortText(m.Description.EN, maxAboutText) || !shortText(m.Description.ZH, maxAboutText):
		return bad("description")
	}
	return nil
}

// named reports a name in at least one language, each of which can be shown.
func named(t meter.LocalizedText) bool {
	return t != (meter.LocalizedText{}) && (t.EN == "" || meter.ValidName(t.EN)) && (t.ZH == "" || meter.ValidName(t.ZH))
}

func shortText(s string, most int) bool {
	odd := func(r rune) bool { return r != '\n' && unicode.IsControl(r) }
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= most && !strings.ContainsFunc(s, odd)
}

func (m Manifest) checkEntrypoint() error {
	if len(m.Entrypoint) == 0 || len(m.Entrypoint) > maxEntryArgs+1 {
		return bad("entrypoint")
	}
	if !cleanRelative(m.Entrypoint[0]) {
		return bad("entrypoint must be a path inside of the folder, with / between its parts")
	}
	for _, arg := range m.Entrypoint[1:] {
		if arg == "" || !shortText(arg, maxEntryArg) || strings.Contains(arg, "\n") {
			return bad("arguments of the entrypoint")
		}
	}
	return nil
}

// cleanRelative accepts one spelling of a path below a folder, the same on
// every system.
func cleanRelative(p string) bool {
	return p != "" && p != "." && len(p) <= maxEntryArg && utf8.ValidString(p) && path.Clean(p) == p &&
		!strings.ContainsAny(p, "\\:") && !strings.ContainsFunc(p, unicode.IsControl) && filepath.IsLocal(filepath.FromSlash(p))
}

func (m Manifest) checkCapabilities() error {
	if len(m.Capabilities) == 0 || !subset(m.Capabilities, capabilities) {
		return bad("capabilities are discover, usage, quota.local and quota.active")
	}
	if !subset(m.UsageModes, []string{ModeIncremental, ModeSnapshot}) || m.Can(CapUsage) != (len(m.UsageModes) > 0) {
		return bad("usage_modes are incremental and snapshot, and go with the capability usage")
	}
	return nil
}

// Can reports something that the adapter can be asked for.
func (m Manifest) Can(capability string) bool { return slices.Contains(m.Capabilities, capability) }

// subset reports a list of some of these, each no more than once.
func subset(list, of []string) bool {
	return !repeats(list) && !slices.ContainsFunc(list, func(one string) bool { return !slices.Contains(of, one) })
}

func repeats(list []string) bool {
	seen := make(map[string]bool, len(list))
	for _, one := range list {
		if seen[one] {
			return true
		}
		seen[one] = true
	}
	return false
}

func (m Manifest) checkCatalog() error {
	switch {
	case slices.ContainsFunc(m.Clients, func(d ManifestClient) bool { return !d.valid() }):
		return bad("clients")
	case slices.ContainsFunc(m.Providers, func(d ManifestProvider) bool { return !named(d.Name) || !validLook(d.Icon, "") }):
		return bad("providers")
	case slices.ContainsFunc(m.Subscriptions, func(d ManifestSubscription) bool { return !m.validSubscription(d) }):
		return bad("subscriptions")
	case !validIDs(m.clientIDs()):
		return bad("id of clients")
	case !validIDs(m.providerIDs()):
		return bad("id of providers")
	case !validIDs(m.subscriptionIDs()):
		return bad("id of subscriptions")
	case len(m.Clients) == 0 && m.Can(CapUsage):
		return bad("usage needs a client")
	}
	return nil
}

func (d ManifestClient) valid() bool {
	return named(d.Name) && (d.ShortName == "" || meter.ValidName(d.ShortName)) && validLook(d.Icon, d.Color)
}

func (m Manifest) validSubscription(d ManifestSubscription) bool {
	return named(d.Name) && validLook(d.Icon, d.Color) && (d.QuotaClient == "" || m.hasClient(d.QuotaClient))
}

func validIDs(ids []string) bool {
	odd := func(id string) bool { return !meter.ValidExtSegment(id) }
	return len(ids) <= maxDescribed && !repeats(ids) && !slices.ContainsFunc(ids, odd)
}

func validLook(icon, color string) bool {
	return (icon == "" || slices.Contains(meter.ExtensionIcons(), icon)) && (color == "" || slices.Contains(meter.ExtensionColors(), color))
}

func idsOf[T any](list []T, id func(T) string) []string {
	out := make([]string, 0, len(list))
	for _, one := range list {
		out = append(out, id(one))
	}
	return out
}

func (m Manifest) clientIDs() []string {
	return idsOf(m.Clients, func(d ManifestClient) string { return d.ID })
}

func (m Manifest) providerIDs() []string {
	return idsOf(m.Providers, func(d ManifestProvider) string { return d.ID })
}

func (m Manifest) subscriptionIDs() []string {
	return idsOf(m.Subscriptions, func(d ManifestSubscription) string { return d.ID })
}

func (m Manifest) hasClient(id string) bool { return slices.Contains(m.clientIDs(), id) }

func (m Manifest) checkCandidates() error {
	if len(m.Candidates) > maxDescribed || slices.ContainsFunc(m.Candidates, func(c ManifestCandidate) bool { return !m.validCandidate(c) }) {
		return bad("candidates name a client and a subscription of the adapter, or a connection of a builtin_client")
	}
	return nil
}

func (m Manifest) validCandidate(c ManifestCandidate) bool {
	if !slices.Contains(m.subscriptionIDs(), c.Subscription) {
		return false
	}
	if c.BuiltinClient != "" {
		return c.Client == "" && label(c.Connection) && meter.BuiltInClient(c.BuiltinClient)
	}
	return maybeName(c.Connection) && m.hasClient(c.Client)
}

func (m Manifest) checkAccess() error {
	switch {
	case len(m.ReadScopes) > maxReadScopes || slices.ContainsFunc(m.ReadScopes, func(s ReadScope) bool { return !s.valid() }):
		return bad("read_scopes")
	case len(m.EnvAllow) > maxEnvAllow || repeats(m.EnvAllow) || slices.ContainsFunc(m.EnvAllow, func(name string) bool { return !safeEnv(name) }):
		return bad("env_allow")
	case !m.Network.empty() && !m.Can(CapQuotaActive):
		return bad("network goes with the capability quota.active")
	case !m.Network.empty() && !m.Network.valid():
		return bad("network has hosts and is only_for quota.active")
	}
	return nil
}

func (n NetworkPolicy) empty() bool { return len(n.Hosts) == 0 && len(n.OnlyFor) == 0 }

func (n NetworkPolicy) valid() bool {
	odd := func(host string) bool { return !hostName.MatchString(host) }
	return slices.Equal(n.OnlyFor, []string{CapQuotaActive}) && len(n.Hosts) > 0 && len(n.Hosts) <= maxHosts && !slices.ContainsFunc(n.Hosts, odd)
}

var (
	hostName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
	envName  = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
)

// These say where a process finds its programs, libraries and folders, or have
// it load something first. The runner sets those that a process needs.
var (
	systemEnv = []string{
		"PATH", "PATHEXT", "HOME", "USER", "LOGNAME", "PWD", "OLDPWD", "SHELL", "IFS", "ENV", "TMPDIR", "TMP", "TEMP",
		"USERPROFILE", "USERNAME", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "PROGRAMDATA", "COMSPEC", "SYSTEMROOT", "SYSTEMDRIVE", "WINDIR",
		"GODEBUG", "GOTRACEBACK", "CLASSPATH", "SHELLOPTS", "BASHOPTS", "PS4", "PROMPT_COMMAND",
		// Whom a program trusts, and through whom it speaks to a service.
		"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY", "FTP_PROXY", "CURL_CA_BUNDLE", "CURL_HOME", "REQUESTS_CA_BUNDLE", "SSLKEYLOGFILE",
	}
	systemEnvPrefixes = []string{
		"LD_", "DYLD_", "BASH_", "ZDOTDIR", "PYTHON", "NODE_", "PERL", "RUBY", "JAVA_", "JDK_", "GIT_", "SSH_", "TOKENBIT_",
		"GCONV_", "GLIBC_", "MALLOC_", "OPENSSL_", "SSL_CERT_", "DOTNET_", "CORECLR_", "COR_PROFILER", "COR_ENABLE_PROFILING", "XDG_",
	}
)

func safeEnv(name string) bool {
	return envName.MatchString(name) && !slices.Contains(systemEnv, name) &&
		!slices.ContainsFunc(systemEnvPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}

func extID(adapter, local string) string { return "ext." + adapter + "." + local }

// Catalog is what the adapter describes, under the names that it has outside.
func (m Manifest) Catalog() meter.Catalog {
	var c meter.Catalog
	for _, d := range m.Clients {
		c.Clients = append(c.Clients, meter.ClientDescriptor{
			ID: extID(m.ID, d.ID), Adapter: m.ID, Name: d.Name, ShortName: d.ShortName, Icon: d.Icon, ColorToken: d.Color,
		})
	}
	for _, d := range m.Providers {
		c.Providers = append(c.Providers, meter.ProviderDescriptor{ID: extID(m.ID, d.ID), Adapter: m.ID, Name: d.Name, Icon: d.Icon})
	}
	for _, d := range m.Subscriptions {
		c.Subscriptions = append(c.Subscriptions, m.describe(d))
	}
	for _, d := range m.Candidates {
		client := d.BuiltinClient
		if d.Client != "" {
			client = extID(m.ID, d.Client)
		}
		c.Candidates = append(c.Candidates, meter.CandidateRule{
			Client: client, Connection: d.Connection, Subscription: extID(m.ID, d.Subscription), Adapter: m.ID,
		})
	}
	return c.Extension(m.ID)
}

func (m Manifest) describe(d ManifestSubscription) meter.SubscriptionDescriptor {
	out := meter.SubscriptionDescriptor{
		ID: extID(m.ID, d.ID), Adapter: m.ID, Name: d.Name, Icon: d.Icon, ColorToken: d.Color, QuotaWay: d.QuotaWay, QuotaTip: d.QuotaTip,
	}
	if d.QuotaClient != "" && (m.Can(CapQuotaActive) || m.Can(CapQuotaLocal)) {
		out.QuotaClient, out.SupportsQuota, out.LocalQuotaOnly = extID(m.ID, d.QuotaClient), true, !m.Can(CapQuotaActive)
	}
	return out
}
