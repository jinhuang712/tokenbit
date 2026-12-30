package meter

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LocalizedText is a text for people in both languages of the interface.
type LocalizedText struct {
	ZH string `json:"zh,omitempty"`
	EN string `json:"en,omitempty"`
}

// ClientDescriptor says how a client is shown. Icon names one of the icons
// that Tokenbit has, and ColorToken one of its colors.
type ClientDescriptor struct {
	ID         string        `json:"id"`
	Adapter    string        `json:"adapter,omitempty"`
	Name       LocalizedText `json:"name"`
	ShortName  string        `json:"short_name,omitempty"`
	Icon       string        `json:"icon,omitempty"`
	ColorToken string        `json:"color,omitempty"`
	BuiltIn    bool          `json:"built_in,omitempty"`
}

// ProviderDescriptor says how the service that answers requests is shown.
type ProviderDescriptor struct {
	ID      string        `json:"id"`
	Adapter string        `json:"adapter,omitempty"`
	Name    LocalizedText `json:"name"`
	Icon    string        `json:"icon,omitempty"`
	BuiltIn bool          `json:"built_in,omitempty"`
}

// SubscriptionDescriptor says how a subscription is shown, and how its quota
// can be asked for.
type SubscriptionDescriptor struct {
	ID         string        `json:"id"`
	Adapter    string        `json:"adapter,omitempty"`
	Name       LocalizedText `json:"name"`
	Icon       string        `json:"icon,omitempty"`
	ColorToken string        `json:"color,omitempty"`

	SupportsQuota  bool          `json:"supports_quota,omitempty"`
	QuotaClient    string        `json:"quota_client,omitempty"` // whose login is asked
	QuotaWay       LocalizedText `json:"quota_way"`              // what a query reads with
	QuotaTip       LocalizedText `json:"quota_tip"`              // what turning it on means
	LocalQuotaOnly bool          `json:"local_quota_only,omitempty"`
	MacOnly        bool          `json:"mac_only,omitempty"`
	BuiltIn        bool          `json:"built_in,omitempty"`
}

// DefaultConnection is the one of a request whose log names none. For Claude Code
// that is the login of a subscription.
const DefaultConnection = "default"

// CandidateRule names the subscription that a connection of a client usually
// belongs to. Without a connection it speaks of all that no earlier rule names.
type CandidateRule struct {
	Client       string `json:"client"`
	Connection   string `json:"connection,omitempty"`
	Subscription string `json:"subscription"`
	Adapter      string `json:"adapter,omitempty"`
}

// ClientConnection is a connection of a client. An empty one stands for all of
// them but Except.
type ClientConnection struct {
	Client, Connection string
	Except             []string
}

// Catalog describes the clients, providers and subscriptions that there are.
// It is only told to people: it holds no command, no path and no secret, and
// decides no bill. Its order is the order in which things are shown.
type Catalog struct {
	Clients       []ClientDescriptor       `json:"clients,omitempty"`
	Providers     []ProviderDescriptor     `json:"providers,omitempty"`
	Subscriptions []SubscriptionDescriptor `json:"subscriptions,omitempty"`
	Candidates    []CandidateRule          `json:"candidates,omitempty"`
}

// What an adapter can choose from: colors of its own, and the logos of makers
// whose models many tools use. The colors and the logos of the built-in tools
// are theirs alone, so that nothing else passes for one of them.
var (
	extensionColors = []string{"teal", "plum", "ochre", "steel", "moss", "rose"}
	extensionIcons  = []string{"deepseek", "grok", "kimi", "mimo", "minimax", "qwen", "zai"}
)

// ExtensionColors lists the color tokens that an adapter can choose from.
func ExtensionColors() []string { return slices.Clone(extensionColors) }

// ExtensionIcons lists the icons that an adapter can choose from.
func ExtensionIcons() []string { return slices.Clone(extensionIcons) }

func byID[T any](list []T, id string, of func(T) string) (T, bool) {
	i := slices.IndexFunc(list, func(one T) bool { return of(one) == id })
	if i < 0 {
		var none T
		return none, false
	}
	return list[i], true
}

func clientID(d ClientDescriptor) string             { return d.ID }
func providerID(d ProviderDescriptor) string         { return d.ID }
func subscriptionID(d SubscriptionDescriptor) string { return d.ID }

// Client finds a client by its ID.
func (c Catalog) Client(id string) (ClientDescriptor, bool) { return byID(c.Clients, id, clientID) }

// Provider finds a provider by its ID.
func (c Catalog) Provider(id string) (ProviderDescriptor, bool) {
	return byID(c.Providers, id, providerID)
}

// Subscription finds a subscription by its ID.
func (c Catalog) Subscription(id string) (SubscriptionDescriptor, bool) {
	return byID(c.Subscriptions, id, subscriptionID)
}

// Candidate is the subscription that a connection usually belongs to, or none.
// It is a hint and never decides a bill.
func (c Catalog) Candidate(client, connection string) string {
	for _, rule := range c.Candidates {
		if rule.covers(client, connection) {
			return rule.Subscription
		}
	}
	return ""
}

func (r CandidateRule) covers(client, connection string) bool {
	return r.Client == client && (r.Connection == "" || r.Connection == connection)
}

// CandidateRank keeps the subscriptions in one order: as the rules name them,
// then as they are described. Those that nothing here knows come last.
func (c Catalog) CandidateRank(sub string) int {
	if i := slices.IndexFunc(c.Candidates, func(r CandidateRule) bool { return r.Subscription == sub }); i >= 0 {
		return i
	}
	if i := slices.IndexFunc(c.Subscriptions, func(d SubscriptionDescriptor) bool { return d.ID == sub }); i >= 0 {
		return len(c.Candidates) + i
	}
	return len(c.Candidates) + len(c.Subscriptions)
}

// SubscriptionConnections lists the connections that Candidate gives to a
// subscription.
func (c Catalog) SubscriptionConnections(sub string) []ClientConnection {
	var out []ClientConnection
	for i, rule := range c.Candidates {
		if rule.Subscription != sub {
			continue
		}
		if one, ok := resolveCandidateConnection(c.Candidates[:i], rule, sub); ok {
			out = append(out, one)
		}
	}
	return out
}

func resolveCandidateConnection(prior []CandidateRule, rule CandidateRule, sub string) (ClientConnection, bool) {
	one := ClientConnection{Client: rule.Client, Connection: rule.Connection}
	for _, before := range prior {
		if before.covers(rule.Client, rule.Connection) {
			return ClientConnection{}, false
		}
		if before.Client == rule.Client && rule.Connection == "" && before.Subscription != sub {
			one.Except = append(one.Except, before.Connection)
		}
	}
	return one, true
}

// Empty reports a catalog that describes nothing.
func (c Catalog) Empty() bool {
	return len(c.Clients)+len(c.Providers)+len(c.Subscriptions)+len(c.Candidates) == 0
}

// OrBuiltin is the catalog, or the built-in one in place of an empty one.
func (c Catalog) OrBuiltin() Catalog {
	if c.Empty() {
		return BuiltinCatalog()
	}
	return c
}

// Merge adds what adapters describe, behind what is there. It changes neither
// of the two catalogs. Of extra it takes only what Extension lets through, so
// nothing there can replace a descriptor or claim a connection that has one.
func (c Catalog) Merge(extra Catalog) Catalog {
	out := Catalog{
		Clients: slices.Clone(c.Clients), Providers: slices.Clone(c.Providers),
		Subscriptions: slices.Clone(c.Subscriptions), Candidates: slices.Clone(c.Candidates),
	}
	out.mergeClients(extra.Clients)
	out.mergeProviders(extra.Providers)
	out.mergeSubscriptions(extra.Subscriptions)
	out.mergeCandidates(extra.Candidates)
	return out
}

func (c *Catalog) mergeClients(extra []ClientDescriptor) {
	for _, d := range extra {
		if _, known := c.Client(d.ID); !known && d.sanitize() {
			c.Clients = append(c.Clients, d)
		}
	}
}

func (c *Catalog) mergeProviders(extra []ProviderDescriptor) {
	for _, d := range extra {
		if _, known := c.Provider(d.ID); !known && d.sanitize() {
			c.Providers = append(c.Providers, d)
		}
	}
}

func (c *Catalog) mergeSubscriptions(extra []SubscriptionDescriptor) {
	for _, d := range extra {
		if _, known := c.Subscription(d.ID); !known && d.sanitize() {
			c.Subscriptions = append(c.Subscriptions, d)
		}
	}
}

func (c *Catalog) mergeCandidates(extra []CandidateRule) {
	// A rule for one connection goes before those for all the others, in
	// whatever order the adapter names them.
	for _, all := range []bool{false, true} {
		for _, rule := range extra {
			if (rule.Connection == "") == all && rule.sanitize() && c.Candidate(rule.Client, rule.Connection) == "" {
				c.Candidates = append(c.Candidates, rule)
			}
		}
	}
}

// Extension is the part of a catalog that an adapter may bring: what is named
// after it, without anything that cannot be shown.
func (c Catalog) Extension(adapter string) Catalog {
	all := Catalog{}.Merge(c)
	all.Clients = slices.DeleteFunc(all.Clients, func(d ClientDescriptor) bool { return d.Adapter != adapter })
	all.Providers = slices.DeleteFunc(all.Providers, func(d ProviderDescriptor) bool { return d.Adapter != adapter })
	all.Subscriptions = slices.DeleteFunc(all.Subscriptions, func(d SubscriptionDescriptor) bool { return d.Adapter != adapter })
	all.Candidates = slices.DeleteFunc(all.Candidates, func(r CandidateRule) bool { return r.Adapter != adapter })
	return all
}

const (
	maxQuotaWay = 48
	maxQuotaTip = 400
)

// sanitize clears what cannot be shown. It fails for a descriptor that is not
// one of an adapter's own.
func (d *ClientDescriptor) sanitize() bool {
	d.BuiltIn = false
	d.Adapter = ownerOf(d.Adapter, d.ID)
	d.Name, d.Icon, d.ColorToken = shownName(d.Name), shownIcon(d.Icon), shownColor(d.ColorToken)
	d.ShortName = shownName(LocalizedText{EN: d.ShortName}).EN
	return ownID(d.Adapter, d.ID)
}

func (d *ProviderDescriptor) sanitize() bool {
	d.BuiltIn = false
	d.Adapter = ownerOf(d.Adapter, d.ID)
	d.Name, d.Icon = shownName(d.Name), shownIcon(d.Icon)
	return ownID(d.Adapter, d.ID)
}

func (d *SubscriptionDescriptor) sanitize() bool {
	d.BuiltIn = false
	d.Adapter = ownerOf(d.Adapter, d.ID)
	d.Name, d.Icon, d.ColorToken = shownName(d.Name), shownIcon(d.Icon), shownColor(d.ColorToken)
	d.QuotaWay, d.QuotaTip = shownText(d.QuotaWay, maxQuotaWay), shownText(d.QuotaTip, maxQuotaTip)
	if !ownID(d.Adapter, d.QuotaClient) { // no adapter asks with the login of another client
		d.QuotaClient, d.SupportsQuota = "", false
	}
	return ownID(d.Adapter, d.ID)
}

func (r *CandidateRule) sanitize() bool {
	r.Adapter = ownerOf(r.Adapter, r.Subscription)
	return ownID(r.Adapter, r.Subscription) && ValidClient(r.Client) && ownedBy(r.Adapter, r.Client) &&
		(r.Connection != "" || ValidExtClient(r.Client)) && Label(r.Connection) == r.Connection
}

// ownerOf is the adapter that is named, or else the one in the ID.
func ownerOf(adapter, id string) string {
	if adapter == "" {
		adapter, _, _ = ParseExtID(id)
	}
	return adapter
}

func shownIcon(name string) string {
	if !slices.Contains(extensionIcons, name) {
		return ""
	}
	return name
}

func shownColor(token string) string {
	if !slices.Contains(extensionColors, token) {
		return ""
	}
	return token
}

func shownName(t LocalizedText) LocalizedText {
	if !ValidName(t.ZH) {
		t.ZH = ""
	}
	if !ValidName(t.EN) {
		t.EN = ""
	}
	return t
}

func shownText(t LocalizedText, most int) LocalizedText {
	shown := func(s string) string {
		odd := func(r rune) bool { return r != '\n' && unicode.IsControl(r) || hidden(r) }
		if !utf8.ValidString(s) || utf8.RuneCountInString(s) > most || strings.ContainsFunc(s, odd) {
			return ""
		}
		return s
	}
	return LocalizedText{ZH: shown(t.ZH), EN: shown(t.EN)}
}

// BuiltinCatalog describes what Tokenbit reads by itself.
func BuiltinCatalog() Catalog {
	same := func(name string) LocalizedText { return LocalizedText{ZH: name, EN: name} }
	client := func(id, name, short, icon, color string) ClientDescriptor {
		return ClientDescriptor{ID: id, Name: same(name), ShortName: short, Icon: icon, ColorToken: color, BuiltIn: true}
	}
	provider := func(id, name, icon string) ProviderDescriptor {
		return ProviderDescriptor{ID: id, Name: same(name), Icon: icon, BuiltIn: true}
	}
	return Catalog{
		Clients: []ClientDescriptor{
			client("claude", "Claude", "Claude", "claude", "claude"),
			client("claude-desktop", "Claude Desktop", "Claude", "claude", "claude"),
			client("codex", "Codex", "Codex", "openai", "chatgpt"),
			client("gemini", "Gemini", "Gemini", "gemini", "google"),
			client("antigravity", "Antigravity", "Antigravity", "antigravity", "google"),
			client("antigravity-cli", "Antigravity CLI", "Antigravity", "antigravity", "google"),
			client("opencode", "OpenCode", "OpenCode", "opencode", "opencode"),
		},
		Providers: []ProviderDescriptor{
			provider("anthropic", "Anthropic", "claude"),
			provider("openai", "OpenAI", "openai"),
			provider("google", "Google", "gemini"),
			provider("opencode-go", "OpenCode Go", "opencode"),
		},
		Subscriptions: builtinSubscriptions(),
		Candidates: []CandidateRule{
			{Client: "codex", Connection: "openai", Subscription: "chatgpt"},
			{Client: "codex", Connection: DefaultConnection, Subscription: "chatgpt"},
			{Client: "claude", Connection: DefaultConnection, Subscription: "claude"}, // any other route is not the login's
			{Client: "gemini", Subscription: "google-ai-ultra"},
			{Client: "antigravity", Subscription: "google-ai-ultra"},
			{Client: "antigravity-cli", Subscription: "google-ai-ultra"},
			{Client: "opencode", Connection: "opencode-go", Subscription: "opencode-go"},
		},
	}
}

func builtinSubscriptions() []SubscriptionDescriptor {
	same := func(name string) LocalizedText { return LocalizedText{ZH: name, EN: name} }
	return []SubscriptionDescriptor{
		{
			ID: "chatgpt", Name: same("ChatGPT"), Icon: "openai", ColorToken: "chatgpt", BuiltIn: true,
			SupportsQuota: true, QuotaClient: "codex", MacOnly: true,
			QuotaWay: LocalizedText{"Codex 当前账号", "Codex login"},
			QuotaTip: LocalizedText{"通过 Codex 以只读方式查询额度，查询前会核对账号\n运行期间约每 4 分钟查询一次，即将用完时每分钟一次", "Asks Codex for the quota, read-only, once the account matches\nAbout every four minutes, every minute when little is left, while the app is open"},
		},
		{
			ID: "claude", Name: same("Claude"), Icon: "claude", ColorToken: "claude", BuiltIn: true,
			SupportsQuota: true, QuotaClient: "claude",
			QuotaWay: LocalizedText{"Claude Code 当前账号", "Claude Code login"},
			QuotaTip: LocalizedText{"优先离线读取本机的状态栏额度或 /usage 缓存；无新鲜本机数据时，在 macOS 沙箱中通过 Claude Code 只读查询额度\n运行期间约每 4 分钟查询一次，即将用完时每分钟一次", "Uses fresh local status line or /usage cache offline first; otherwise asks Claude Code read-only in a macOS sandbox\nAbout every four minutes, every minute when little is left, while the app is open"},
		},
		{
			ID: "google-ai-ultra", Name: same("Google AI Ultra"), Icon: "antigravity", ColorToken: "google", BuiltIn: true,
			SupportsQuota: true, QuotaClient: "antigravity-cli", MacOnly: true,
			QuotaWay: LocalizedText{"Antigravity CLI 当前账号", "Antigravity CLI login"},
			QuotaTip: LocalizedText{"通过 Antigravity CLI 查询额度，无法核对账号，查询时可能会刷新登录状态\n运行期间约每 4 分钟查询一次，即将用完时每分钟一次", "Asks the Antigravity CLI, which may renew its login; the account cannot be checked\nAbout every four minutes, every minute when little is left, while the app is open"},
		},
		{
			ID: "opencode-go", Name: same("OpenCode Go"), Icon: "opencode", ColorToken: "opencode", BuiltIn: true,
			SupportsQuota: true, QuotaClient: "opencode",
			QuotaWay: LocalizedText{"OpenCode 保存的 Go 密钥", "Go key saved by OpenCode"},
			QuotaTip: LocalizedText{"此密钥仅用于查询用量，Tokenbit 不会保存密钥\n运行期间约每 4 分钟查询一次，即将用完时每分钟一次", "Uses the key only to ask for the usage, and never stores it\nAbout every four minutes, every minute when little is left, while the app is open"},
		},
	}
}
