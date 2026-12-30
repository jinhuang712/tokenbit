package adapter

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func text(en string) meter.LocalizedText { return meter.LocalizedText{EN: en} }

// acmeManifest is a manifest that uses everything there is.
func acmeManifest() Manifest {
	return Manifest{
		Protocol: 1, ID: "acme", Version: "1.0.0", Name: text("Acme"), Description: text("Reads Acme."), Entrypoint: []string{"bin/adapter", "--quiet"},
		Capabilities: []string{CapDiscover, CapUsage, CapQuotaLocal, CapQuotaActive}, UsageModes: []string{ModeIncremental, ModeSnapshot},
		Clients:       []ManifestClient{{ID: "app", Name: text("Acme App"), Color: "teal"}, {ID: "codex", Name: text("Acme Codex")}},
		Providers:     []ManifestProvider{{ID: "cloud", Name: text("Acme Cloud"), Icon: "qwen"}},
		Subscriptions: []ManifestSubscription{{ID: "pro", Name: text("Acme Pro"), QuotaClient: "app"}, {ID: "free", Name: text("Acme Free")}},
		Candidates:    []ManifestCandidate{{Client: "app", Subscription: "pro"}, {BuiltinClient: "opencode", Connection: "acme", Subscription: "pro"}},
		ReadScopes:    []ReadScope{{Root: "home", Relative: ".acme"}, {Root: "vscode_storage", Relative: "acme.app/logs"}},
		EnvAllow:      []string{"ACME_API_KEY"}, Network: NetworkPolicy{Hosts: []string{"api.acme.example"}, OnlyFor: []string{CapQuotaActive}},
	}
}

func encode(t *testing.T, m Manifest) []byte {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAManifestSurvivesItsOwnText(t *testing.T) {
	m, err := DecodeManifest(encode(t, acmeManifest()))
	if err != nil || !reflect.DeepEqual(m, acmeManifest()) {
		t.Fatalf("%+v %v", m, err)
	}
}

// refusedManifests changes one thing after the other, none of which is allowed.
func refusedManifests(t *testing.T, changes map[string]func(*Manifest)) {
	t.Helper()
	for name, change := range changes {
		m := acmeManifest()
		change(&m)
		if _, err := DecodeManifest(encode(t, m)); !errors.Is(err, ErrManifest) {
			t.Errorf("%s is accepted: %v", name, err)
		}
	}
}

func TestAManifestIsStrict(t *testing.T) {
	refusedManifests(t, map[string]func(*Manifest){
		"another protocol":              func(m *Manifest) { m.Protocol = 2 },
		"an ID with a dot":              func(m *Manifest) { m.ID = "a.b" },
		"no version":                    func(m *Manifest) { m.Version = "" },
		"no name":                       func(m *Manifest) { m.Name = meter.LocalizedText{} },
		"an address for a name":         func(m *Manifest) { m.Name = text("me@example.com") },
		"no entrypoint":                 func(m *Manifest) { m.Entrypoint = nil },
		"an absolute entrypoint":        func(m *Manifest) { m.Entrypoint = []string{"/bin/sh"} },
		"an entrypoint outside":         func(m *Manifest) { m.Entrypoint = []string{"../adapter"} },
		"an entrypoint that turns back": func(m *Manifest) { m.Entrypoint = []string{"bin/../../adapter"} },
		"an entrypoint of Windows":      func(m *Manifest) { m.Entrypoint = []string{`bin\adapter`} },
		"an entrypoint on a drive":      func(m *Manifest) { m.Entrypoint = []string{"C:/adapter"} },
		"an endless argument":           func(m *Manifest) { m.Entrypoint = []string{"a", strings.Repeat("x", maxEntryArg+1)} },
		"too many arguments":            func(m *Manifest) { m.Entrypoint = append([]string{"a"}, make([]string, maxEntryArgs+1)...) },
		"an unknown capability":         func(m *Manifest) { m.Capabilities = append(m.Capabilities, "shell") },
		"no capability":                 func(m *Manifest) { m.Capabilities = nil },
		"usage without a mode":          func(m *Manifest) { m.UsageModes = nil },
		"an unknown mode":               func(m *Manifest) { m.UsageModes = []string{"stream"} },
		"a client twice":                func(m *Manifest) { m.Clients = append(m.Clients, m.Clients[0]) },
		"a client with a full name":     func(m *Manifest) { m.Clients[0].ID = "ext.acme.app" },
		"the color of a built-in tool":  func(m *Manifest) { m.Clients[0].Color = "claude" },
		"the logo of a built-in tool":   func(m *Manifest) { m.Providers[0].Icon = "openai" },
		"the login of another client":   func(m *Manifest) { m.Subscriptions[0].QuotaClient = "claude" },
	})
}

func TestAManifestAsksForNoMoreThanItMay(t *testing.T) {
	refusedManifests(t, map[string]func(*Manifest){
		"a candidate of nobody":         func(m *Manifest) { m.Candidates[0].Client = "other" },
		"a path for a connection":       func(m *Manifest) { m.Candidates[0].Connection = "Users/me" },
		"a candidate for two clients":   func(m *Manifest) { m.Candidates[0].BuiltinClient = "opencode" },
		"all of a built-in client":      func(m *Manifest) { m.Candidates[1].Connection = "" },
		"a client that is not built in": func(m *Manifest) { m.Candidates[1].BuiltinClient = "app" },
		"somebody else's subscription":  func(m *Manifest) { m.Candidates[0].Subscription = "claude" },
		"an unknown root":               func(m *Manifest) { m.ReadScopes[0].Root = "system" },
		"all of a root":                 func(m *Manifest) { m.ReadScopes[0].Relative = "." },
		"a scope outside":               func(m *Manifest) { m.ReadScopes[0].Relative = "../x" },
		"the search path":               func(m *Manifest) { m.EnvAllow = []string{"PATH"} },
		"a library to load":             func(m *Manifest) { m.EnvAllow = []string{"DYLD_INSERT_LIBRARIES"} },
		"another library to load":       func(m *Manifest) { m.EnvAllow = []string{"LD_PRELOAD"} },
		"a key of Tokenbit":             func(m *Manifest) { m.EnvAllow = []string{"TOKENBIT_GO_KEY"} },
		"the folder of Windows":         func(m *Manifest) { m.EnvAllow = []string{"APPDATA"} },
		"a variable in small letters":   func(m *Manifest) { m.EnvAllow = []string{"acme_key"} },
		"the network for usage":         func(m *Manifest) { m.Network.OnlyFor = []string{CapUsage, CapQuotaActive} },
		"a host with a path":            func(m *Manifest) { m.Network.Hosts = []string{"acme.example/x"} },
		"the network without a use":     func(m *Manifest) { m.Capabilities = []string{CapDiscover, CapUsage} },
	})
}

func TestAManifestIsOneTextWithoutMore(t *testing.T) {
	whole := string(encode(t, acmeManifest()))
	for name, data := range map[string]string{
		"an unknown field": strings.Replace(whole, `"protocol"`, `"command":"rm","protocol"`, 1), "two values": whole + whole, "nothing": "",
		"too much": whole + strings.Repeat(" ", maxManifestSize),
	} {
		if _, err := DecodeManifest([]byte(data)); !errors.Is(err, ErrManifest) {
			t.Errorf("%s is accepted: %v", name, err)
		}
	}
}

func TestNoVariableSteersAProgram(t *testing.T) {
	for _, name := range []string{
		"SHELLOPTS", "BASHOPTS", "GCONV_PATH", "GLIBC_TUNABLES", "OPENSSL_CONF", "SSL_CERT_FILE", "SSL_CERT_DIR", "HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY",
		"DOTNET_STARTUP_HOOKS", "COR_PROFILER", "COR_PROFILER_PATH", "CORECLR_PROFILER", "NODE_OPTIONS", "PYTHONSTARTUP", "PYTHONPATH", "RUBYOPT", "PERL5OPT",
		"JAVA_TOOL_OPTIONS", "BASH_ENV", "ENV", "IFS",
	} {
		m := acmeManifest()
		m.EnvAllow = []string{name}
		if _, err := DecodeManifest(encode(t, m)); !errors.Is(err, ErrManifest) {
			t.Errorf("%s is allowed: %v", name, err)
		}
	}
	for _, name := range []string{"ACME_API_KEY", "OPENAI_API_KEY", "COR_KEY", "ENVIRONMENT_TOKEN"} {
		if !safeEnv(name) {
			t.Error("a key is refused:", name)
		}
	}
}

func TestTheCatalogOfAManifestIsNamedAfterIt(t *testing.T) {
	c := acmeManifest().Catalog()
	if len(c.Clients) != 2 || c.Clients[1].ID != "ext.acme.codex" || c.Clients[0].BuiltIn || c.Providers[0].ID != "ext.acme.cloud" {
		t.Fatalf("%+v", c)
	}
	pro, _ := c.Subscription("ext.acme.pro")
	if !pro.SupportsQuota || pro.QuotaClient != "ext.acme.app" || pro.LocalQuotaOnly {
		t.Fatalf("%+v", pro)
	}
	if free, _ := c.Subscription("ext.acme.free"); free.SupportsQuota {
		t.Fatal("a quota that nobody can be asked for")
	}
	all := meter.BuiltinCatalog().Merge(c)
	if all.Candidate("opencode", "acme") != "ext.acme.pro" || all.Candidate("opencode", "other") != "" || all.Candidate("ext.acme.app", "x") != "ext.acme.pro" {
		t.Fatal(all.Candidates)
	}
}
