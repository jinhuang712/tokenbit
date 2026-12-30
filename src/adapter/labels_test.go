package adapter

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// Each of these names a person or a place on a disk.
var paths = []string{
	"C:/Users/secret-person/.ssh/id_rsa", "c:secret-person", `C:\Users\secret-person`, "Users/secret-person/private/key", "Users/secret-person", "users/secret-person/x",
	"/Users/secret-person", "home/secret-person", "private/secret-person", "tmp/secret-person", "var/secret-person", "etc/secret-person", "Library/secret-person",
	"Windows/secret-person", "x/Users/secret-person", "file:/Users/secret-person", "secret-person/.ssh", "secret-person/.ssh/id_rsa", "secret-person/..", "../secret-person",
	"secret-person/", "secret-person//x", "a/secret-person/b/c", "secret-person@example.com", "~/secret-person",
}

func TestNoPathPassesForAName(t *testing.T) {
	for _, path := range paths {
		if got := cleanName(path) + cleanModel(path); got != "" {
			t.Errorf("%s stays %s", path, got)
		}
	}
	for _, model := range []string{"gpt-5.2", "claude-opus-5-5", "vendor/model", "vendor/org/model-1", "openrouter/vendor/model:free", "llama3.1:8b", "us.vendor.model-v1:0", "home"} {
		if cleanModel(model) != model {
			t.Error("a model is lost:", model)
		}
	}
	for _, name := range []string{"default", "team-1", "1.0.0-beta+7", "github-copilot", "ext.acme.cloud", "five_hour"} {
		if cleanName(name) != name {
			t.Error("a name is lost:", name)
		}
	}
	for _, name := range []string{"a/b", "a:b", "a..b", "", " ", strings.Repeat("x", 129)} {
		if cleanName(name) != "" {
			t.Errorf("%q passes", name)
		}
	}
	if cleanModel(strings.Repeat("x", 100)+"/"+strings.Repeat("x", 100)) != "" {
		t.Error("a model that the index refuses")
	}
}

// Wherever an adapter can write a text, a path in it goes no further.
func TestNoPathGetsPastTheSanitizer(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	for _, path := range paths {
		e := anEvent()
		e.ID, e.Model, e.Provider, e.Connection, e.Version = path, path, path, path, path
		r := usageOf(e)
		r.Rejections = []meter.LimitRejection{{Period: path, AsOf: at}}
		r.Observations = []meter.Observation{aReading(func(o *meter.Observation) { o.Pool, o.Label, o.Period, o.Account = path, path, path, path })}
		used, err := s.Usage(forApp, r)
		if err != nil {
			t.Fatal(path, err)
		}
		if _, err := s.Verify(SourceUsage{Client: forApp.Client, Profile: forApp.Profile, Result: used}); err != nil {
			t.Error("what was cleaned is refused later:", path, err)
		}
		found, err := s.Discovery(DiscoveryResult{
			Profiles:    []ProfileDiscovery{{Client: "ext.acme.app", Profile: path, Name: path}},
			Connections: []ConnectionDiscovery{{Client: "ext.acme.app", Profile: path, Connection: path, Provider: path, Model: path}},
			Hints:       []SubscriptionHint{{Client: "ext.acme.app", Subscription: "ext.acme.pro", Profile: path, Connection: path, Account: path}},
			Offers:      []QuotaOffer{{Client: "ext.acme.app", Subscription: "ext.acme.pro", Profile: path, Account: path}},
		})
		if err != nil {
			t.Fatal(path, err)
		}
		for _, v := range []any{used, found} {
			if data, err := json.Marshal(v); err != nil || strings.Contains(string(data), "secret-person") {
				t.Errorf("%s: %s %v", path, data, err)
			}
		}
	}
	// Two pools stay two, even if neither has a name that can be kept.
	pool := func(name string) string {
		r := usageOf()
		r.Observations = []meter.Observation{aReading(func(o *meter.Observation) { o.Pool = name })}
		got, err := s.Usage(forApp, r)
		if err != nil {
			t.Fatal(err)
		}
		return got.Observations[0].Pool
	}
	one, again, two := pool("a/b"), pool("a/b"), pool("a/c")
	if one != again || one == two || pool("main") != "main" {
		t.Error(one, again, two)
	}
}

// The name of a field can be an address as well as its value can.
func TestNoErrorRepeatsAField(t *testing.T) {
	for _, line := range []string{
		`{"type":"usage","client":"app","secret-person@example.com":1}`, `{"type":"usage","id":{"secret-person":1}}`, `{"type":"usage","input_tokens":"secret-person"}`,
		`{"type":"usage","at":"secret-person"}`, `{"type":"secret-person"}`, `{"secret-person":`,
		`{"type":"usage","id":"a","client":"app","at":"2026-01-02T03:04:05Z"}` + "\n" + `{"type":"gap","reason":"secret-person@example.com","count":1}`,
	} {
		reg := RegisteredAdapter{ID: "acme", Manifest: acmeManifest()}
		if _, err := DecodeIngest(reg, []byte(line+"\n"+usageEnd)); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", line, err)
		}
	}
	whole := string(encode(t, acmeManifest()))
	for _, odd := range []string{`"secret-person@example.com":1,"protocol"`, `"name":{"secret-person":1},"protocol"`, `"id":["secret-person"],"protocol"`} {
		if _, err := DecodeManifest([]byte(strings.Replace(whole, `"protocol"`, odd, 1))); !errors.Is(err, ErrManifest) || strings.Contains(err.Error(), "secret") {
			t.Error(err)
		}
	}
	if _, err := DecodeManifest([]byte(strings.Replace(whole, `"protocol"`, `"x":1,"protocol"`, 1))); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Error("nobody can tell what is wrong:", err)
	}
}
