package quota

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

const testClaudeAccount = "a1b2c3d4-0000-4000-8000-00000000000b"

var testClaudeSource = Source{Client: "claude", Profile: "p", Account: "claude-p", Subscription: "claude"}

func testOrganizationAccount() string { return "org-" + meter.Hash(strings.ToLower(testOrganization)) }

func claudeLoginRecord(cache any) map[string]any {
	login := map[string]any{"oauthAccount": map[string]any{"accountUuid": testClaudeAccount, "organizationUuid": testOrganization}}
	if cache != nil {
		login["cachedUsageUtilization"] = cache
	}
	return login
}

func claudeCacheRecord(at time.Time, windows map[string]any) map[string]any {
	return map[string]any{"fetchedAtMs": at.UnixMilli(), "accountUuid": testClaudeAccount, "utilization": windows}
}

// cached has Claude Code show its quota some time ago.
func (h claudeHome) cached(ago time.Duration, windows map[string]any) {
	h.t.Helper()
	h.write(h.path+".json", claudeLoginRecord(claudeCacheRecord(h.now.Add(-ago), windows)))
}

func (h claudeHome) loginSamples() []meter.Sample {
	return readClaudeLogin(h.path).samples(testClaudeSource, h.now)
}

func TestClaudeCodeKeepsItsOwnQuota(t *testing.T) {
	h := newClaudeHome(t)
	five, week := h.now.Add(4*time.Hour), h.now.Add(48*time.Hour)
	cache := claudeCacheRecord(h.now.Add(-time.Minute), map[string]any{
		"five_hour":      map[string]any{"utilization": 7, "resets_at": five.Format("2006-01-02T15:04:05.999999-07:00")},
		"seven_day":      map[string]any{"utilization": 32, "utilization_precise": 31.9, "resets_at": week.Format(time.RFC3339)},
		"seven_day_opus": nil,
	})
	cache["accountUuid"] = strings.ToUpper(testClaudeAccount) // the case says nothing
	h.write(h.path+".json", claudeLoginRecord(cache))
	got := h.loginSamples()
	if len(got) != 2 {
		t.Fatalf("got %d windows", len(got))
	}
	for i, want := range []struct {
		period  string
		minutes int64
		used    float64
		reset   time.Time
	}{{"5h", 300, 7, five}, {"weekly", 10080, 31.9, week}} {
		one := got[i]
		if one.Period != want.period || one.Minutes != want.minutes || *one.Used != want.used || !one.Reset.Equal(want.reset) || !one.AsOf.Equal(h.now.Add(-time.Minute)) {
			t.Errorf("read %+v", one)
		}
		if one.Account != testOrganizationAccount() || one.Origin != "claude_usage_cache" || one.Pool != "claude" || one.Fixed || one.Profile != "p" || one.Client != "claude" || one.Subscription != "claude" {
			t.Errorf("belongs to %+v", one)
		}
	}
}

func TestTheQuotaOfAnotherLoginIsNotTaken(t *testing.T) {
	h := newClaudeHome(t)
	windows := map[string]any{"seven_day": map[string]any{"utilization": 32, "resets_at": h.now.Add(48 * time.Hour).Format(time.RFC3339)}}
	for name, change := range map[string]func(login, account, cache map[string]any){
		"another account":      func(_, _, c map[string]any) { c["accountUuid"] = "00000000-0000-4000-8000-00000000000c" },
		"a cache of nobody":    func(_, _, c map[string]any) { delete(c, "accountUuid") },
		"a login of nobody":    func(_, a, _ map[string]any) { delete(a, "accountUuid") },
		"nobody on both sides": func(_, a, c map[string]any) { delete(a, "accountUuid"); delete(c, "accountUuid") },
		"no organization":      func(_, a, _ map[string]any) { delete(a, "organizationUuid") },
		"no login":             func(l, _, _ map[string]any) { delete(l, "oauthAccount") },
		"no time":              func(_, _, c map[string]any) { c["fetchedAtMs"] = 0 },
		"a time to come":       func(_, _, c map[string]any) { c["fetchedAtMs"] = h.now.Add(time.Second).UnixMilli() },
		"an old time":          func(_, _, c map[string]any) { c["fetchedAtMs"] = h.now.Add(-meter.WindowTTL - time.Second).UnixMilli() },
	} {
		cache := claudeCacheRecord(h.now, windows)
		login := claudeLoginRecord(cache)
		account, ok := login["oauthAccount"].(map[string]any)
		if !ok {
			t.Fatalf("%s: oauthAccount is not an object", name)
		}
		change(login, account, cache)
		h.write(h.path+".json", login)
		if got := h.loginSamples(); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	h.write(h.path+".json", claudeLoginRecord(claudeCacheRecord(h.now, windows)))
	if got := h.loginSamples(); len(got) != 1 {
		t.Fatal("the unchanged record gives nothing", got)
	}
}

// One window that says nothing does not take the other with it.
func TestAWindowOfTheCacheStandsAlone(t *testing.T) {
	h := newClaudeHome(t)
	reset := h.now.Add(4 * time.Hour).Format(time.RFC3339)
	week := map[string]any{"utilization": 32, "resets_at": h.now.Add(48 * time.Hour).Format(time.RFC3339)}
	for name, five := range map[string]any{
		"missing":             nil,
		"no percentage":       map[string]any{"utilization": nil, "resets_at": reset},
		"below nothing":       map[string]any{"utilization": -1, "resets_at": reset},
		"above everything":    map[string]any{"utilization": 101, "resets_at": reset},
		"a word":              map[string]any{"utilization": "some", "resets_at": reset},
		"a reset in words":    map[string]any{"utilization": 1, "resets_at": "tomorrow"},
		"a reset in seconds":  map[string]any{"utilization": 1, "resets_at": h.now.Add(time.Hour).Unix()},
		"a reset that passed": map[string]any{"utilization": 1, "resets_at": h.now.Add(-time.Hour).Format(time.RFC3339)},
		"a reset far away":    map[string]any{"utilization": 1, "resets_at": h.now.Add(48 * time.Hour).Format(time.RFC3339)},
		"another form":        []int{1},
	} {
		h.cached(time.Minute, map[string]any{"five_hour": five, "seven_day": week})
		if got := h.loginSamples(); len(got) != 1 || got[0].Period != "weekly" || *got[0].Used != 32 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for name, five := range map[string]any{
		"null":    map[string]any{"utilization": 0, "utilization_precise": 0, "resets_at": nil},
		"empty":   map[string]any{"utilization": 0, "resets_at": ""},
		"missing": map[string]any{"utilization": 0},
	} {
		h.cached(time.Minute, map[string]any{"five_hour": five, "seven_day": week})
		if got := h.loginSamples(); len(got) != 2 || !got[0].Reset.IsZero() || *got[0].Used != 0 || got[0].Period != "5h" {
			t.Errorf("a reset that is %s: %+v", name, got)
		}
	}
}

func TestAnOldCacheAsksForUsage(t *testing.T) {
	h := newClaudeHome(t)
	windows := map[string]any{"seven_day": map[string]any{"utilization": 32, "resets_at": h.now.Add(48 * time.Hour).Format(time.RFC3339)}}
	read := func() Result { return testClaudeSource.Read(t.Context(), t.TempDir(), h.projects(), "") }
	h.cached(time.Minute, windows)
	if got := read(); got.Code != "" || len(got.Samples) != 1 || got.Samples[0].Origin != "claude_usage_cache" {
		t.Fatalf("a new cache: %+v", got)
	}
	h.cached(time.Hour, windows)
	if got := read(); got.Code != "claude_cache_stale" || len(got.Samples) != 0 {
		t.Fatalf("an old cache: %+v", got)
	}
	h.write(h.path+".json", map[string]any{"oauthAccount": claudeLoginRecord(nil)["oauthAccount"], "cachedUsageUtilization": nil})
	if got := read(); got.Code != "relay_missing" {
		t.Fatalf("no cache: %+v", got)
	}
}

func TestWhichRecordNamesTheLogin(t *testing.T) {
	login := func(organization string) string {
		return fmt.Sprintf(`{"oauthAccount":{"organizationUuid":%q}}`, organization)
	}
	for _, tc := range []struct {
		name, folder         string
		inside, beside, want string // none for a record that is not there
	}{
		{"the usual folder", ".claude", login("left-over"), login("present"), "present"},
		{"the usual folder without one beside it", ".claude", login("only"), "", "only"},
		{"a folder of its own", "work", login("present"), login("stranger"), "present"},
		{"a folder of its own without one inside", "work", "", login("only"), "only"},
		{"no record", ".claude", "", "", ""},
		// The other record may be of an earlier login, so it proves nothing.
		{"logged out", ".claude", login("left-over"), "{}", ""},
		{"an empty organization", ".claude", login("left-over"), login(""), ""},
		{"half a record", ".claude", login("left-over"), login("present")[:20], ""},
		{"an empty record", ".claude", login("left-over"), " ", ""},
		{"a record that is too long", ".claude", login("left-over"), login("present") + strings.Repeat(" ", claudeLoginLimit), ""},
		{"logged out of a folder of its own", "work", "{}", login("left-over"), ""},
	} {
		home := filepath.Join(t.TempDir(), tc.folder)
		for file, record := range map[string]string{filepath.Join(home, ".claude.json"): tc.inside, home + ".json": tc.beside} {
			if record == "" {
				continue
			}
			if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte(record), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
		want := ""
		if tc.want != "" {
			want = "org-" + meter.Hash(tc.want)
		}
		if got := claudeOrganization(home); got != want {
			t.Errorf("%s: %q, want the one that is %q", tc.name, got, tc.want)
		}
	}
}

// What stands in the way of the record is no reason to believe the other one.
func TestARecordThatCannotBeReadIsNotReplaced(t *testing.T) {
	for name, block := range map[string]func(file string) error{
		"a folder":            func(file string) error { return os.Mkdir(file, 0o700) },
		"a link that is dead": func(file string) error { return os.Symlink(file+".gone", file) },
		"a record of another": func(file string) error { return os.WriteFile(file, []byte("{}"), 0) },
	} {
		h := claudeHome{t: t, path: filepath.Join(t.TempDir(), ".claude")}
		h.write(filepath.Join(h.path, ".claude.json"), claudeLoginRecord(nil))
		if claudeOrganization(h.path) == "" {
			t.Fatal("the record inside is not found")
		}
		if err := block(h.path + ".json"); err != nil {
			t.Skipf("%s: %v", name, err)
		}
		if got := claudeOrganization(h.path); got != "" {
			t.Errorf("%s: the login is %q", name, got)
		}
	}
}

// Many keep their settings in a repository and link to them.
func TestARecordBehindALink(t *testing.T) {
	h := newClaudeHome(t)
	h.cachedWeek(time.Minute, 30)
	kept := filepath.Join(t.TempDir(), "dotfiles", "claude.json")
	if err := errors.Join(os.MkdirAll(filepath.Dir(kept), 0o700), os.Rename(h.path+".json", kept)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(kept, h.path+".json"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	got := readClaudeQuota(t.TempDir(), testClaudeSource, h.projects(), "", h.now)
	if len(got.Samples) != 1 || got.Samples[0].Account != testOrganizationAccount() {
		t.Errorf("%+v", got)
	}
}

func TestALargeOrOddRecordStillNamesTheLogin(t *testing.T) {
	h := newClaudeHome(t)
	login := claudeLoginRecord("a form that is not known yet")
	login["projects"] = strings.Repeat("x", 5<<20)
	h.write(h.path+".json", login)
	if got := claudeOrganization(h.path); got != testOrganizationAccount() {
		t.Errorf("the login is %q", got)
	}
	if got := h.loginSamples(); len(got) != 0 {
		t.Error(got)
	}
}
