package quota

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var savedGoFixture = Source{Client: "opencode", Subscription: "opencode-go", Profile: "default-profile", Account: OpenCodeLogin}

func TestSavedGoCredentialRequiresExactEntry(t *testing.T) {
	if !savedGoFixture.Valid() || !savedGoFixture.UsesOpenCodeLogin() {
		t.Fatal("saved-login source rejected")
	}
	source := savedGoFixture
	source.KeyEnv = "TOKENBIT_GO_KEY"
	if source.Valid() {
		t.Fatal("an environment source cannot share the saved-login account")
	}
	source.KeyEnv = ""
	source.Account = "other-account"
	if source.Valid() || source.UsesOpenCodeLogin() {
		t.Fatal("empty environment slot treated as a saved login")
	}

	for name, data := range map[string]string{
		"another provider": `{"opencode":{"type":"api","key":"other-fixture"}}`,
		"different case":   `{"OpenCode-Go":{"type":"api","key":"other-fixture"}}`,
		"different field":  `{"opencode-go":{"type":"api","Key":"other-fixture"}}`,
		"oauth":            `{"opencode-go":{"type":"oauth","key":"other-fixture"}}`,
		"invalid key":      `{"opencode-go":{"type":"api","key":"fixture\nkey"}}`,
		"empty key":        `{"opencode-go":{"type":"api","key":""}}`,
		"malformed":        `{"opencode-go":{"type":"api","key":"other-fixture"}} []`,
		"oversize":         strings.Repeat(" ", goAuthLimit+1),
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "auth.json"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if fp, code := GoKeyFingerprint(t.Context(), savedGoFixture, root); fp != "" || code != "go_login_missing" {
				t.Fatal("unusable saved login accepted")
			}
		})
	}

	root := t.TempDir()
	if fp, code := GoKeyFingerprint(t.Context(), savedGoFixture, root); fp != "" || code != "go_login_missing" {
		t.Fatal("missing login accepted")
	}
	target := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(target, []byte(`{"opencode-go":{"type":"api","key":"other-fixture"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "auth.json")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if fp, code := GoKeyFingerprint(t.Context(), savedGoFixture, root); fp != "" || code != "go_login_missing" {
		t.Fatal("symlinked login accepted")
	}
}

func TestSavedGoUsageUsesPinnedLoginAtFixedEndpoint(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "auth.json")
	writeLogin := func(key string) {
		t.Helper()
		data := fmt.Sprintf(`{"opencode":{"type":"api","key":"other-fixture"},"opencode-go":{"type":"api","key":%q}}`, key)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeLogin(goFixtureKey)
	pin, code := GoKeyFingerprint(t.Context(), savedGoFixture, root)
	if pin != goKeyFingerprint(goFixtureKey) || code != "" {
		t.Fatal("saved login fingerprint disagrees with the dedicated key source")
	}
	requests := 0
	transport := goFixtureTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != http.MethodGet || req.URL.String() != "https://opencode.ai/inference/go/v1/usage" || req.Header.Get("Authorization") != "Bearer "+goFixtureKey {
			t.Fatal("saved login used for the wrong request")
		}
		body := `{"usage":{"rolling":{"status":"ok","percent":33,"resetsAt":"2026-11-21T17:00:00Z"}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	read := func(pin string) Result {
		return (goClient{lookup: func(string) string {
			t.Fatal("saved login consulted the environment")
			return ""
		}, transport: transport, now: func() time.Time { return goFixtureTime }}).read(t.Context(), savedGoFixture, root, pin)
	}
	if got := read(""); got.Code != "credential_changed" || requests != 0 {
		t.Fatal("request sent without a pin")
	}
	if got := read(pin); got.Code != "partial_response" || len(got.Samples) != 1 || got.Samples[0].Account != OpenCodeLogin || got.Subject != pin || requests != 1 {
		t.Fatal("pinned login did not return usage")
	}
	writeLogin("rotated-fixture")
	if got := read(pin); got.Code != "credential_changed" || got.Subject != "" || len(got.Samples) != 0 || requests != 1 {
		t.Fatal("changed credential reached the endpoint")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := read(pin); got.Code != "go_login_missing" || got.Subject != "" || len(got.Samples) != 0 || requests != 1 {
		t.Fatal("missing login reached the endpoint")
	}
}
