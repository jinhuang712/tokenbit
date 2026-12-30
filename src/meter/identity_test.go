package meter

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNamesOfClients(t *testing.T) {
	long := strings.Repeat("a", 32)
	for name, want := range map[string]struct{ builtIn, ext bool }{
		"codex": {true, false}, "claude": {true, false}, "claude-desktop": {true, false}, "opencode": {true, false},
		"gemini": {true, false}, "antigravity": {true, false}, "antigravity-cli": {true, false},
		"ext.acme.app": {false, true}, "ext.a-1.b_2": {false, true}, "ext." + long + "." + long: {false, true},
		"": {}, "bogus": {}, "Codex": {}, "ext": {}, "ext.": {}, "ext.acme": {}, "ext.acme.": {}, "ext..app": {},
		"ext.acme.app.more": {}, "ext.acme.app:one": {}, "ext.Acme.app": {}, "ext.acme.a/b": {}, "ext.acme.-app": {}, "ext.acme.äpp": {},
		"ext.acme.app\n": {}, "ext." + long + "a.app": {}, "codex.acme.app": {},
	} {
		if got := BuiltInClient(name); got != want.builtIn {
			t.Errorf("%q is built in: %v", name, got)
		}
		if got := ValidExtClient(name); got != want.ext {
			t.Errorf("%q is of an adapter: %v", name, got)
		}
		if got := want.builtIn || want.ext; ValidClient(name) != got || Known(name) != got {
			t.Errorf("%q is a client: %v", name, ValidClient(name))
		}
	}
	if adapter, local, ok := ParseExtID("ext.acme.pro"); adapter != "acme" || local != "pro" || !ok {
		t.Error(adapter, local, ok)
	}
	if adapter, local, ok := ParseExtID("ext.acme"); adapter != "" || local != "" || ok {
		t.Error("half a name was split", adapter, local)
	}
}

// The owner's own labels go on as they were, and an adapter speaks only for what
// is named after it in full.
func TestNamesOfSubscriptions(t *testing.T) {
	for name, want := range map[string]struct{ kept, ofAcme, ofNobody bool }{
		"chatgpt": {true, false, true}, "zai-coding": {true, false, true}, "zai:coding": {true, false, true}, "team/plan": {true, false, true},
		"ext.acme.pro": {true, true, false}, "ext.other.pro": {true, false, false},
		"ext.acme": {true, false, false}, "ext.acme.pro.more": {true, false, false}, "ext.Acme.pro": {true, false, false}, "ext.": {true, false, false},
		"ext.acme.pro:me": {true, false, false}, "ext.acme:me": {true, false, false}, "": {false, false, true}, "a plan": {false, false, true},
	} {
		if got := ValidSubscription(name); got != want.kept {
			t.Errorf("%q can be kept: %v", name, got)
		}
		if got := ownID("acme", name); got != want.ofAcme {
			t.Errorf("%q is named after acme: %v", name, got)
		}
		if got := ownedBy("", name); got != want.ofNobody {
			t.Errorf("%q is outside of the extensions: %v", name, got)
		}
		if got := ownedBy("acme", name); got != (want.ofAcme || want.ofNobody) {
			t.Errorf("acme may speak of %q: %v", name, got)
		}
	}
}

// The settings hold on to the names of an adapter, whether or not it is still
// there, and refuse names that nothing can have.
func TestPreferencesKeepExtensionNames(t *testing.T) {
	rule := `{"client":%q,"connection":"default","from":"2026-01-01T00:00:00Z","subscription":%q,"kind":"included"}`
	window := `{"client":%q,"subscription":%q,"account":"me","pool":"main","as_of":"2026-01-01T00:00:00Z","window_minutes":300,"used_percent":4,"fixed_reset":false}`
	fill := func(text, client, sub string) string {
		return strings.Replace(strings.Replace(text, "%q", `"`+client+`"`, 1), "%q", `"`+sub+`"`, 1)
	}
	for text, want := range map[string]bool{
		`{"disabled":["ext.acme.app"]}`:                                                                                    true,
		`{"disabled":["bogus"]}`:                                                                                           false,
		`{"disabled":["ext.acme"]}`:                                                                                        false,
		`{"bindings":[` + fill(rule, "ext.acme.app", "ext.acme.pro") + `]}`:                                                true,
		`{"bindings":[` + fill(rule, "claude", "anything-at-all") + `]}`:                                                   true,
		`{"bindings":[` + fill(rule, "ext.acme:app", "ext.acme.pro") + `]}`:                                                false,
		`{"bindings":[` + fill(rule, "claude", "ext.acme.pro:me") + `]}`:                                                   true,
		`{"windows":[` + fill(window, "ext.acme.app", "ext.acme.pro") + `]}`:                                               true,
		`{"windows":[` + fill(window, "bogus", "ext.acme.pro") + `]}`:                                                      false,
		`{"billing_days":{"ext.acme.pro":3,"ext.acme.pro:me":4,"default":1,"zai-coding:one":5}}`:                           true,
		`{"billing_days":{"ext.acme:me":3,"ext.mine":4}}`:                                                                  true, // labels that somebody chose before there were adapters
		`{"bindings":[` + fill(rule, "claude", "ext.mine") + `]}`:                                                          true,
		`{"bindings":[` + fill(rule, "claude", "zai:coding") + `]}`:                                                        true,
		`{"payments":[{"subscription":"ext.acme.pro","kind":"subscription","at":"2026-01-01T00:00:00Z","usd_cents":1}]}`:   true,
		`{"payments":[{"subscription":"ext.acme.pro:x","kind":"subscription","at":"2026-01-01T00:00:00Z","usd_cents":1}]}`: true,
		`{"clients":["ext.acme.app"]}`:                                                                                     false,
	} {
		if _, err := DecodePreferences([]byte(text)); (err == nil) != want {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestBillingOfAnExtension(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadPreferences(dir); err != nil {
		t.Fatal(err)
	}
	if err := SaveBilling(dir, "ext.acme.pro me", "", 3, nil); !errors.Is(err, ErrSettings) {
		t.Fatal("a name that nothing can have was taken", err)
	}
	if err := SaveBilling(dir, "ext.acme.pro", "me", 7, &Payment{Subscription: "ext.acme.pro", Account: "me", Kind: "subscription", At: time.Now().Add(-time.Hour), Cents: 900}); err != nil {
		t.Fatal(err)
	}
	p, err := ReadPreferences(dir)
	if err != nil || p.BillingDay("ext.acme.pro", "me") != 7 || p.BillingDay("ext.acme.pro", "you") != 1 || len(p.Payments) != 1 {
		t.Fatal(p, err)
	}
}

// These settings were written before there were adapters, when any label could
// name a subscription. Everything in them has to go on as it was.
func TestSettingsFromBeforeTheAdapters(t *testing.T) {
	const label = "ext.acme.pro:me"
	at, dir := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), t.TempDir()
	saved := `{
  "disabled": ["gemini"],
  "notifications": true,
  "bindings": [{"client":"claude","connection":"default","from":"2026-01-01T00:00:00Z","subscription":"ext.acme.pro:me","kind":"included"}],
  "payments": [{"subscription":"ext.acme.pro:me","kind":"subscription","at":"2026-01-01T00:00:00Z","usd_cents":2000}],
  "prices": [],
  "windows": [{"client":"claude","subscription":"ext.acme.pro:me","account":"me","pool":"main","as_of":"2026-01-01T00:00:00Z","window_minutes":300,"used_percent":4,"fixed_reset":false}],
  "resets": [{"at":"2026-01-01T00:00:00Z","account":"me","subscription":"ext.acme.pro:me","pool":"main","window_minutes":300,"before_used_percent":50,"after_used_percent":0,"kind":"manual"}],
  "billing_days": {"ext.acme.pro:me":4}
}
`
	if err := os.WriteFile(filepath.Join(dir, PreferencesFile), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := ReadPreferences(dir)
	if err != nil || len(p.Bindings) != 1 || len(p.Payments) != 1 || len(p.Windows) != 1 || len(p.Resets) != 1 || p.BillingDay(label, "") != 4 {
		t.Fatalf("%+v %v", p, err)
	}
	if sub, kind, _ := p.Bind(Event{Client: "claude", Connection: "default", At: at}); sub != label || kind != "included" {
		t.Fatal("the rule no longer holds", sub, kind)
	}
	if err := SaveBilling(dir, label, "", 9, nil); err != nil {
		t.Fatal(err)
	}
	if p, err = ReadPreferences(dir); err != nil || p.BillingDay(label, "") != 9 || p.Bindings[0].Subscription != label {
		t.Fatalf("%+v %v", p, err)
	}
	// It names no plan of the adapter, and no adapter can speak for it.
	if _, _, ok := ParseExtID(label); ok || ownID("acme", label) || ownedBy("acme", label) {
		t.Fatal("the label passes for the plan of an adapter")
	}
}
