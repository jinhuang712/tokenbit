package meter

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// acme is what an adapter brings.
func acme() Catalog {
	return Catalog{
		Clients:   []ClientDescriptor{{ID: "ext.acme.app", Adapter: "acme", Name: LocalizedText{ZH: "艾克米", EN: "Acme App"}, ShortName: "Acme", Icon: "kimi", ColorToken: "teal"}},
		Providers: []ProviderDescriptor{{ID: "ext.acme.api", Adapter: "acme", Name: LocalizedText{EN: "Acme"}}},
		Subscriptions: []SubscriptionDescriptor{{
			ID: "ext.acme.pro", Adapter: "acme", Name: LocalizedText{EN: "Acme Pro"}, ColorToken: "plum", SupportsQuota: true, QuotaClient: "ext.acme.app",
			QuotaWay: LocalizedText{EN: "Acme login"}, QuotaTip: LocalizedText{EN: "Asks Acme\nNow and then"},
		}},
		Candidates: []CandidateRule{{Client: "ext.acme.app", Subscription: "ext.acme.pro", Adapter: "acme"}},
	}
}

func TestBuiltinCatalogIsWhole(t *testing.T) {
	c := BuiltinCatalog()
	colors := []string{"claude", "chatgpt", "google", "opencode"}
	for _, d := range c.Clients {
		if !BuiltInClient(d.ID) || !d.BuiltIn || d.Name.EN == "" || d.Name.ZH == "" || d.ShortName == "" || d.Icon == "" || !slices.Contains(colors, d.ColorToken) {
			t.Errorf("%+v", d)
		}
	}
	if len(c.Clients) != 7 {
		t.Error(len(c.Clients), "clients")
	}
	for _, d := range c.Subscriptions {
		if !d.BuiltIn || !d.SupportsQuota || !BuiltInClient(d.QuotaClient) || d.QuotaWay.ZH == "" || d.QuotaWay.EN == "" || d.QuotaTip.ZH == "" || d.QuotaTip.EN == "" || !slices.Contains(colors, d.ColorToken) {
			t.Errorf("%+v", d)
		}
	}
	for _, d := range c.Providers {
		if !d.BuiltIn || d.Name.EN == "" || d.Icon == "" {
			t.Errorf("%+v", d)
		}
	}
	for route, want := range map[[2]string]string{
		{"codex", "openai"}: "chatgpt", {"codex", "default"}: "chatgpt", {"codex", "azure"}: "",
		{"claude", "default"}: "claude", {"claude", "anything"}: "", {"claude", "custom-endpoint"}: "", {"claude", "anthropic-api"}: "", {"claude", ""}: "", {"claude-desktop", "default"}: "",
		{"gemini", "x"}: "google-ai-ultra", {"antigravity", "x"}: "google-ai-ultra", {"antigravity-cli", ""}: "google-ai-ultra",
		{"opencode", "opencode-go"}: "opencode-go", {"opencode", "anthropic"}: "", {"ext.acme.app", "default"}: "", {"", ""}: "",
	} {
		if got := c.Candidate(route[0], route[1]); got != want {
			t.Errorf("%v points to %q, want %q", route, got, want)
		}
	}
	order := []string{"unheard-of", "opencode-go", "google-ai-ultra", "claude", "chatgpt"}
	slices.SortFunc(order, func(a, b string) int { return c.CandidateRank(a) - c.CandidateRank(b) })
	if !slices.Equal(order, []string{"chatgpt", "claude", "google-ai-ultra", "opencode-go", "unheard-of"}) {
		t.Error(order)
	}
	if got := c.SubscriptionConnections("chatgpt"); !reflect.DeepEqual(got, []ClientConnection{{Client: "codex", Connection: "openai"}, {Client: "codex", Connection: "default"}}) {
		t.Error(got)
	}
	if got := c.SubscriptionConnections("claude"); !reflect.DeepEqual(got, []ClientConnection{{Client: "claude", Connection: "default"}}) {
		t.Error(got)
	}
	if got := c.SubscriptionConnections("google-ai-ultra"); !reflect.DeepEqual(got, []ClientConnection{{Client: "gemini"}, {Client: "antigravity"}, {Client: "antigravity-cli"}}) {
		t.Error(got)
	}
	if got := c.SubscriptionConnections("other"); got != nil {
		t.Error(got)
	}
}

func TestMergeAddsBehindWhatIsThere(t *testing.T) {
	before, extra := BuiltinCatalog(), acme()
	c := before.Merge(extra)
	if !reflect.DeepEqual(before, BuiltinCatalog()) || !reflect.DeepEqual(extra, acme()) {
		t.Fatal("a merge changed one of its sides")
	}
	client, ok := c.Client("ext.acme.app")
	if !ok || !reflect.DeepEqual(client, extra.Clients[0]) || c.Clients[0].ID != "claude" || c.Clients[7].ID != "ext.acme.app" {
		t.Error(client, ok)
	}
	if sub, ok := c.Subscription("ext.acme.pro"); !ok || !reflect.DeepEqual(sub, extra.Subscriptions[0]) {
		t.Error(sub, ok)
	}
	if p, ok := c.Provider("ext.acme.api"); !ok || p.Name.EN != "Acme" {
		t.Error(p, ok)
	}
	if c.Candidate("ext.acme.app", "anything") != "ext.acme.pro" || c.CandidateRank("ext.acme.pro") <= c.CandidateRank("opencode-go") {
		t.Error("the subscription is not found by its client")
	}
	if again := c.Merge(extra); !reflect.DeepEqual(again, c) {
		t.Error("what is known was added once more")
	}
	c.Clients[0].ID = "changed"
	if before.Clients[0].ID != "claude" {
		t.Error("the merged catalog shares its lists")
	}
}

func TestMergeLeavesTheBuiltInAlone(t *testing.T) {
	grab := Catalog{
		Clients: []ClientDescriptor{
			{ID: "claude", Name: LocalizedText{EN: "Mine"}, BuiltIn: true}, {ID: "claude", Adapter: "acme"}, {ID: "bogus", Adapter: "acme"},
			{ID: "ext.other.app", Adapter: "acme"}, {ID: "ext.acme", Adapter: "acme"},
		},
		Providers:     []ProviderDescriptor{{ID: "openai", Adapter: "acme"}},
		Subscriptions: []SubscriptionDescriptor{{ID: "chatgpt", Adapter: "acme", QuotaClient: "ext.acme.app"}, {ID: "ext.other.pro", Adapter: "acme"}},
		Candidates: []CandidateRule{
			{Client: "codex", Connection: "openai", Subscription: "ext.acme.pro", Adapter: "acme"},     // it has one
			{Client: "claude", Connection: "default", Subscription: "ext.acme.pro", Adapter: "acme"},   // so has the login of Claude Code
			{Client: "gemini", Connection: "somewhere", Subscription: "ext.acme.pro", Adapter: "acme"}, // and any of Gemini
			{Client: "opencode", Subscription: "ext.acme.pro", Adapter: "acme"},                        // all of a client that is not its own
			{Client: "claude", Subscription: "ext.acme.pro", Adapter: "acme"},
			{Client: "ext.other.app", Subscription: "ext.acme.pro", Adapter: "acme"},
			{Client: "ext.acme.app", Subscription: "chatgpt", Adapter: "acme"},
			{Client: "ext.acme.app", Subscription: "ext.other.pro", Adapter: "acme"},
			{Client: "bogus", Connection: "x", Subscription: "ext.acme.pro", Adapter: "acme"},
			{Client: "ext.acme.app", Connection: "a b", Subscription: "ext.acme.pro", Adapter: "acme"},
		},
	}
	if got := BuiltinCatalog().Merge(grab); !reflect.DeepEqual(got, BuiltinCatalog()) {
		data, _ := json.MarshalIndent(got, "", " ")
		t.Fatalf("something slipped in: %s", data)
	}
	// A connection that nobody has is free.
	free := Catalog{Candidates: []CandidateRule{
		{Client: "opencode", Connection: "acme", Subscription: "ext.acme.pro"}, {Client: "claude", Connection: "custom-endpoint", Subscription: "ext.acme.pro"},
	}}
	got := BuiltinCatalog().Merge(free)
	for route, want := range map[[2]string]string{
		{"opencode", "acme"}: "ext.acme.pro", {"opencode", "opencode-go"}: "opencode-go",
		{"claude", "custom-endpoint"}: "ext.acme.pro", {"claude", "default"}: "claude", {"claude", "other"}: "",
	} {
		if sub := got.Candidate(route[0], route[1]); sub != want {
			t.Errorf("%v points to %q, want %q", route, sub, want)
		}
	}
}

func TestMergeClearsWhatCannotBeShown(t *testing.T) {
	c := acme()
	c.Clients[0].Name, c.Clients[0].ShortName = LocalizedText{ZH: "/Users/me", EN: "a\x1b[31m"}, strings.Repeat("x", 49)
	c.Clients[0].Icon, c.Clients[0].ColorToken, c.Clients[0].BuiltIn = "../ui/close", "google", true
	c.Subscriptions[0].QuotaClient, c.Subscriptions[0].ColorToken = "codex", "#ff0000"
	c.Subscriptions[0].QuotaWay.EN, c.Subscriptions[0].QuotaTip.EN = strings.Repeat("x", maxQuotaWay+1), "a\rb"
	got := BuiltinCatalog().Merge(c)
	if d, _ := got.Client("ext.acme.app"); d != (ClientDescriptor{ID: "ext.acme.app", Adapter: "acme"}) {
		t.Errorf("%+v", d)
	}
	if d, _ := got.Subscription("ext.acme.pro"); d != (SubscriptionDescriptor{ID: "ext.acme.pro", Adapter: "acme", Name: LocalizedText{EN: "Acme Pro"}}) {
		t.Errorf("%+v", d)
	}
}

// A name from an adapter shows every character it has, in the order it has them.
func TestNamesHideNothing(t *testing.T) {
	for _, r := range []rune{
		0x200b, 0x200c, 0x200d, 0x200e, 0x200f, 0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069, 0xfeff,
		0x00ad, 0x061c, 0x2028, 0x2029, 0x2060, 0xe0061,
	} {
		name := "Cl" + string(r) + "aude"
		c := acme()
		c.Clients[0].Name, c.Clients[0].ShortName = LocalizedText{ZH: name, EN: "Acme"}, name
		c.Providers[0].Name.EN, c.Subscriptions[0].Name.EN = name, name
		c.Subscriptions[0].QuotaWay.EN, c.Subscriptions[0].QuotaTip.EN = name, "Two\n"+name
		got := BuiltinCatalog().Merge(c)
		client, _ := got.Client("ext.acme.app")
		provider, _ := got.Provider("ext.acme.api")
		sub, _ := got.Subscription("ext.acme.pro")
		if client.Name != (LocalizedText{EN: "Acme"}) || client.ShortName != "" || provider.Name.EN != "" || sub.Name.EN != "" || sub.QuotaWay.EN != "" || sub.QuotaTip.EN != "" {
			t.Errorf("%U slipped in: %+v %+v %+v", r, client, provider, sub)
		}
		if ValidName(name) {
			t.Errorf("%U is in a name", r)
		}
	}
	for _, name := range []string{"Acme Pro", "艾克米专业版", "Ünïcode ✨", "عكمي"} {
		if !ValidName(name) {
			t.Errorf("%q is refused", name)
		}
	}
	// The settings hold what the owner chose, and are read as before.
	if _, err := DecodePreferences([]byte(`{"account_aliases":{"me":"👩‍💻 work"}}`)); err != nil {
		t.Error("an alias of the owner spoils the settings", err)
	}
}

func TestIconsOfAnAdapter(t *testing.T) {
	icon := func(name string) [3]string {
		c := acme()
		c.Clients[0].Icon, c.Providers[0].Icon, c.Subscriptions[0].Icon = name, name, name
		got := BuiltinCatalog().Merge(c)
		client, _ := got.Client("ext.acme.app")
		provider, _ := got.Provider("ext.acme.api")
		sub, _ := got.Subscription("ext.acme.pro")
		return [3]string{client.Icon, provider.Icon, sub.Icon}
	}
	for _, name := range []string{"claude", "openai", "antigravity", "gemini", "opencode", "ui/close", `ui\close`, "../claude", "ui", "close", "Kimi", ""} {
		if got := icon(name); got != ([3]string{}) {
			t.Errorf("%q is shown as %q", name, got)
		}
	}
	for _, name := range []string{"deepseek", "grok", "kimi", "mimo", "minimax", "qwen", "zai"} {
		if got := icon(name); got != ([3]string{name, name, name}) || !slices.Contains(ExtensionIcons(), name) {
			t.Errorf("%q is shown as %q", name, got)
		}
	}
}

// Every connection belongs to one subscription, whichever way it is asked.
func TestConnectionsAgreeWithCandidates(t *testing.T) {
	c := BuiltinCatalog().Merge(Catalog{Candidates: []CandidateRule{
		{Client: "ext.acme.app", Subscription: "ext.acme.pro"}, {Client: "ext.acme.app", Connection: "lite", Subscription: "ext.acme.lite"},
		{Client: "ext.acme.app", Connection: "team", Subscription: "ext.acme.pro"}, {Client: "opencode", Connection: "acme", Subscription: "ext.acme.pro"},
	}})
	subs := []string{"chatgpt", "claude", "google-ai-ultra", "opencode-go", "ext.acme.pro", "ext.acme.lite"}
	for _, client := range []string{"codex", "claude", "gemini", "opencode", "ext.acme.app"} {
		for _, connection := range []string{"openai", "default", "opencode-go", "acme", "lite", "team", "other"} {
			var claimed []string
			for _, sub := range subs {
				for _, one := range c.SubscriptionConnections(sub) {
					if one.Client == client && (one.Connection == connection || one.Connection == "" && !slices.Contains(one.Except, connection)) && !slices.Contains(claimed, sub) {
						claimed = append(claimed, sub)
					}
				}
			}
			want := []string{c.Candidate(client, connection)}
			if want[0] == "" {
				want = nil
			}
			if !slices.Equal(claimed, want) {
				t.Errorf("%s by %s belongs to %q, want %q", client, connection, claimed, want)
			}
		}
	}
}

func TestExtensionKeepsToOneAdapter(t *testing.T) {
	all := acme()
	all.Clients = append(all.Clients, ClientDescriptor{ID: "ext.other.app"}, BuiltinCatalog().Clients[0])
	if got := all.Extension("acme"); !reflect.DeepEqual(got, acme()) {
		t.Errorf("%+v", got)
	}
	if got := all.Extension("other"); len(got.Clients) != 1 || got.Clients[0].Adapter != "other" || len(got.Subscriptions)+len(got.Candidates)+len(got.Providers) != 0 {
		t.Errorf("%+v", got)
	}
	if !(Catalog{}).Empty() || acme().Empty() || !reflect.DeepEqual(Catalog{}.OrBuiltin(), BuiltinCatalog()) || !reflect.DeepEqual(acme().OrBuiltin(), acme()) {
		t.Error("an empty catalog is not told from another")
	}
}
