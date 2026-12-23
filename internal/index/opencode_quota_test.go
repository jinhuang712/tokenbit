package index

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

func TestQuotaGoLoginRequiresDefaultEnabledProfile(t *testing.T) {
	db := database(t)
	roots, env := quotaFixture(t, db, "opencode")
	login := env
	login.Account, login.KeyEnv = quota.OpenCodeLogin, ""
	if path := db.quotaPath(login, roots); path != roots[0].Path {
		t.Fatal("default profile not available")
	}
	extra, err := canonicalRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	profileConfig(t, db.dir, "opencode", extra, "work")
	env.Profile = profileID("opencode", extra)
	if path := db.quotaPath(env, roots); path != extra {
		t.Fatal("explicit extra-profile environment source changed")
	}
	added := login
	added.Profile = env.Profile
	if path := db.quotaPath(added, roots); path != "" {
		t.Fatal("saved login allowed for an added profile")
	}
	writeProfileFixture(t, filepath.Join(db.dir, meter.PreferencesFile), `{"disabled":["opencode"]}`)
	if path := db.quotaPath(login, roots); path != "" {
		t.Fatal("saved login allowed after disabling OpenCode")
	}
}

type goFetchCall struct {
	source quota.Source
	path   string
	pin    string
}

func assertNoPrivateGoDetails(t *testing.T, ctx context.Context, db *Store, forbidden ...string) {
	t.Helper()
	r, err := db.Query(ctx, Request{Command: "windows"})
	if err != nil || len(r.Windows) != 0 {
		t.Fatal("disabled login committed a late reading", err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal("private login details exposed in report", err)
	}
	for _, secret := range forbidden {
		if strings.Contains(string(data), secret) {
			t.Fatal("private login details exposed in report")
		}
	}
}

func assertDuplicateEnvExcluded(t *testing.T, ctx context.Context, db *Store, env quota.Source) {
	t.Helper()
	bindings, err := db.bindings(ctx)
	if err != nil || len(bindings) != 2 {
		t.Fatal("missing enabled sources", err)
	}
	for _, b := range bindings {
		if b.Source == env && (b.Code != "duplicate_credential" || b.Pin != "") {
			t.Fatal("active saved login failed to exclude a credential alias")
		}
	}
}

func TestQuotaGoLoginOptInPinAndDuplicateEnvironmentKey(t *testing.T) {
	db := database(t)
	roots, env := quotaFixture(t, db, "opencode")
	login := env
	login.Account, login.KeyEnv = quota.OpenCodeLogin, ""
	const key = "synthetic-shared-go-credential"
	t.Setenv(env.KeyEnv, key)
	writeProfileFixture(t, filepath.Join(roots[0].Path, "auth.json"), `{"opencode-go":{"type":"api","key":"`+key+`"}}`)
	writeProfileFixture(t, filepath.Join(db.dir, meter.PreferencesFile), `{"disabled":[]}`)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	calls, actions, updated := make(chan goFetchCall, 4), make(chan QuotaAction, 8), make(chan struct{}, 8)
	fetch := func(src quota.Source, work context.Context, _, path, pin string) quota.Result {
		calls <- goFetchCall{src, path, pin}
		<-work.Done()
		now := time.Now().UTC()
		return quota.Result{Subject: pin, Samples: []meter.Sample{src.Sample("go", now, now.Add(time.Hour), 300, 20)}}
	}
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{roots: roots, actions: actions, notify: func() { updated <- struct{}{} }, fetch: fetch})
	triggerQuotaRefresh(t, ctx, actions, "quota update did not complete")
	if len(calls) != 0 {
		t.Fatal("refresh fetched without a grant")
	}
	actions <- QuotaAction{Source: login, Enable: true}
	waitQuotaSignal(t, ctx, updated, "quota update did not complete")
	started := waitQuotaSignal(t, ctx, calls, "granted source did not dispatch")
	expected, code := quota.GoKeyFingerprint(t.Context(), env, "")
	if code != "" || expected == "" || started != (goFetchCall{login, roots[0].Path, expected}) {
		t.Fatal("saved login dispatched with the wrong source or pin")
	}
	if bindings, err := db.bindings(ctx); err != nil || len(bindings) != 1 || bindings[0].Pin != expected {
		t.Fatal("pin was not committed before dispatch", err)
	}
	actions <- QuotaAction{Source: env, Enable: true}
	waitQuotaSignal(t, ctx, updated, "quota update did not complete")
	waitQuotaSignal(t, ctx, updated, "quota update did not complete")
	assertDuplicateEnvExcluded(t, ctx, db, env)
	if len(calls) != 0 {
		t.Fatal("duplicate credential dispatched")
	}
	actions <- QuotaAction{Source: login}
	waitQuotaSignal(t, ctx, updated, "quota update did not complete")
	triggerQuotaRefresh(t, ctx, actions, "quota update did not complete")
	assertNoPrivateGoDetails(t, ctx, db, key, expected, roots[0].Path)
}

// A key that changed on its own stops the queries. Switching the source off and
// on again takes the new one, without the readings of the old.
func TestNewGoKeyIsTakenWhenTheOwnerSwitchesAgain(t *testing.T) {
	db := database(t)
	roots, src := quotaFixture(t, db, "opencode")
	writeProfileFixture(t, filepath.Join(db.dir, meter.PreferencesFile), `{"disabled":[]}`)
	t.Setenv(src.KeyEnv, "synthetic-first")
	first, _ := quota.GoKeyFingerprint(t.Context(), src, "")
	now := time.Now().UTC()
	b := quotaBinding{Source: src, Enabled: true, Pin: first}
	if err := db.saveQuota(t.Context(), b, []meter.Sample{src.Sample("go", now.Add(-time.Hour), now.Add(time.Hour), 300, 80)}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(src.KeyEnv, "synthetic-second")
	second, _ := quota.GoKeyFingerprint(t.Context(), src, "")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	actions, updated := make(chan QuotaAction, 4), make(chan struct{}, 8)
	fetch := func(src quota.Source, _ context.Context, _, _, pin string) quota.Result {
		at := time.Now().UTC()
		return quota.Result{Subject: pin, Samples: []meter.Sample{src.Sample("go", at, at.Add(time.Hour), 300, 20)}}
	}
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{roots: roots, actions: actions, notify: func() { updated <- struct{}{} }, fetch: fetch})
	saved := func(code string) quotaBinding {
		t.Helper()
		for {
			all, err := db.bindings(ctx)
			if err != nil || len(all) != 1 {
				t.Fatal(all, err)
			}
			if all[0].Code == code {
				return all[0]
			}
			waitQuotaSignal(t, ctx, updated, "no "+code)
		}
	}
	if b := saved("credential_changed"); b.Pin != first {
		t.Fatal("the new key was taken without the owner")
	}
	actions <- QuotaAction{Source: src}
	actions <- QuotaAction{Source: src, Enable: true}
	if b := saved("ok"); b.Pin != second || b.Renew {
		t.Fatal("the new key was not taken")
	}
	var readings int
	if err := db.db.QueryRowContext(ctx, "SELECT count(*) FROM windows").Scan(&readings); err != nil || readings != 1 {
		t.Fatal("the readings of the old key stayed", readings, err)
	}
}
