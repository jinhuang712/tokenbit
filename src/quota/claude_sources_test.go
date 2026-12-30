package quota

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// claudePass is what a status line passed on some time ago.
type claudePass struct {
	transcript string
	ago        time.Duration
	limits     map[string]any
}

func (h claudeHome) captures(dir string, s Source, one claudePass) {
	h.t.Helper()
	data, err := json.Marshal(one.limits)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := CaptureClaude(dir, s, h.projects(), claudePayload(one.transcript, string(data)), h.now.Add(-one.ago)); err != nil {
		h.t.Fatal(err)
	}
}

// passes has a status line pass its quota on some time ago, a negative one for
// a time to come. Its transcript has no answer to go by.
func (h claudeHome) passes(dir string, s Source, ago time.Duration, limits map[string]any) {
	h.t.Helper()
	transcript := filepath.Join(h.projects(), "work", "relay.jsonl")
	if err := errors.Join(os.MkdirAll(filepath.Dir(transcript), 0o700), os.WriteFile(transcript, nil, 0o600)); err != nil {
		h.t.Fatal(err)
	}
	h.captures(dir, s, claudePass{transcript, ago, limits})
}

func (h claudeHome) relayed(dir string, s Source, ago time.Duration, used float64) {
	h.t.Helper()
	h.passes(dir, s, ago, map[string]any{"seven_day": h.window(used, 48*time.Hour)})
}

// login has the owner of the folder sign in.
func (h claudeHome) login(organization string) {
	h.t.Helper()
	h.write(h.path+".json", map[string]any{"oauthAccount": map[string]any{"accountUuid": testClaudeAccount, "organizationUuid": organization}})
}

func (h claudeHome) cachedWeek(ago time.Duration, used float64) {
	h.t.Helper()
	h.cached(ago, map[string]any{"seven_day": map[string]any{"utilization": used, "resets_at": h.now.Add(48 * time.Hour).Format(time.RFC3339)}})
}

// One rule holds for every source: the newest reading says which window runs,
// and the highest counter of that window counts.
func TestSourcesAgreeOnTheWindowThatRuns(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	reading := func(origin string, ago time.Duration, used float64, left time.Duration) meter.Sample {
		one := testClaudeSource.Sample("claude", now.Add(-ago), now.Add(left), 10080, used)
		one.Origin = origin
		if left == 0 {
			one.Reset = time.Time{}
		}
		return one
	}
	const line, cache, day = "claude_statusline", "claude_usage_cache", 24 * time.Hour
	for _, tc := range []struct {
		name string
		want meter.Sample
		rest []meter.Sample
	}{
		{"a higher counter of the same window", reading(line, 2*time.Minute, 60, day), []meter.Sample{reading(cache, time.Minute, 50, day)}},
		{"a higher counter in the cache", reading(cache, 2*time.Minute, 60, day), []meter.Sample{reading(line, time.Minute, 50, day)}},
		{"a reset that is a second off", reading(line, 2*time.Minute, 60, day), []meter.Sample{reading(cache, time.Minute, 50, day+time.Second)}},
		{"the newer of equal counters", reading(cache, time.Minute, 60, day), []meter.Sample{reading(line, 2*time.Minute, 60, day)}},
		{"a tie", reading(line, time.Minute, 60, day), []meter.Sample{reading(cache, time.Minute, 60, day)}},
		{"another window", reading(cache, time.Minute, 1, 2*day), []meter.Sample{reading(line, 2*time.Minute, 90, day)}},
		{"another login whose window ends earlier", reading(line, time.Minute, 1, day), []meter.Sample{reading(cache, 2*time.Minute, 90, 2*day)}},
		{"the later reset of one moment", reading(cache, time.Minute, 1, 2*day), []meter.Sample{reading(line, time.Minute, 90, day)}},
		{"a reset against none of one moment", reading(cache, time.Minute, 1, day), []meter.Sample{reading(line, time.Minute, 90, 0)}},
		{"the newest without a reset", reading(cache, time.Minute, 1, 0), []meter.Sample{reading(line, 2*time.Minute, 90, day)}},
		{"two without a reset", reading(cache, time.Minute, 1, 0), []meter.Sample{reading(line, 2*time.Minute, 90, 0)}},
		{"the higher of two without a reset at one moment", reading(cache, time.Minute, 90, 0), []meter.Sample{reading(line, time.Minute, 1, 0)}},
		{"a tie without a reset", reading(line, time.Minute, 1, 0), []meter.Sample{reading(cache, time.Minute, 1, 0)}},
		{"three of two windows", reading(line, 3*time.Minute, 60, day), []meter.Sample{reading(cache, time.Minute, 50, day), reading(line, 2*time.Minute, 90, 2*day)}},
	} {
		for _, all := range [][]meter.Sample{append([]meter.Sample{tc.want}, tc.rest...), append(slices.Clone(tc.rest), tc.want)} {
			got := presentClaudeSamples(all)
			if len(got) != 1 || got[0].Origin != tc.want.Origin || !got[0].AsOf.Equal(tc.want.AsOf) || *got[0].Used != *tc.want.Used {
				t.Errorf("%s: %+v", tc.name, got)
			}
		}
	}
}

func TestAnySourceCanHaveTheHighestCounter(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		plugin, relay, cache float64
		want                 time.Duration // when it was read
	}{
		{"the plugin", 60, 50, 50, 2 * time.Minute},
		{"the relay", 50, 60, 50, time.Minute},
		{"the cache", 50, 50, 60, 3 * time.Minute},
	} {
		h, dir := newClaudeHome(t), t.TempDir()
		h.session("busy", 2*time.Minute, tc.plugin)
		h.cachedWeek(3*time.Minute, tc.cache)
		h.relayed(dir, testClaudeSource, time.Minute, tc.relay)
		got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now)
		if got.Code != "" || len(got.Samples) != 1 || *got.Samples[0].Used != 60 || !got.Samples[0].AsOf.Equal(h.now.Add(-tc.want)) || got.Samples[0].Account != testOrganizationAccount() {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

func TestSourcesCompleteEachOther(t *testing.T) {
	h := newClaudeHome(t)
	h.session("busy", 2*time.Minute, 85) // knows only the week
	h.cached(5*time.Minute, map[string]any{
		"five_hour": map[string]any{"utilization": 4, "resets_at": nil},
		"seven_day": map[string]any{"utilization": 80, "resets_at": h.now.Add(48 * time.Hour).Format(time.RFC3339)},
	})
	got := readClaudeQuota(t.TempDir(), testClaudeSource, h.projects(), "", h.now).Samples
	if len(got) != 2 || got[0].Origin != "claude_usage_cache" || *got[0].Used != 4 || got[1].Origin != "claude_statusline" || *got[1].Used != 85 {
		t.Fatalf("%+v", got)
	}
}

// One poll never splits a login over two accounts, even while the record of the
// login cannot be read. A name that the owner chose stays on all of it, since
// the usage has that name too.
func TestOneAccountForEverySource(t *testing.T) {
	for binding, want := range map[string]string{"claude-p": testOrganizationAccount(), "org-of-another-day": testOrganizationAccount(), "work": "work"} {
		h, dir, source := newClaudeHome(t), t.TempDir(), testClaudeSource
		source.Account = binding
		check := func(when string, origins ...string) {
			t.Helper()
			got := readClaudeQuota(dir, source, h.projects(), "", h.now).Samples
			if len(got) != len(origins) {
				t.Fatalf("%s, %s: %+v", binding, when, got)
			}
			for i, one := range got {
				if one.Account != want || one.Origin != origins[i] {
					t.Errorf("%s, %s: %s of %s", binding, when, one.Origin, one.Account)
				}
			}
		}
		five := map[string]any{"five_hour": map[string]any{"utilization": 4, "resets_at": h.now.Add(time.Hour).Format(time.RFC3339)}}
		h.login(testOrganization)
		h.relayed(dir, source, time.Minute, 20)
		check("the relay alone", "claude_statusline")
		h.write(h.path+".json", map[string]any{})
		check("the relay, logged out", "claude_statusline")
		if err := os.WriteFile(h.path+".json", []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		check("the relay, with half a record", "claude_statusline")
		if got := ReadClaude(dir, source, h.now); len(got.Samples) != 1 || got.Samples[0].Account != binding {
			t.Errorf("the relay of %s itself: %+v", binding, got)
		}
		h.cached(2*time.Minute, five)
		check("the relay beside the cache", "claude_usage_cache", "claude_statusline")
		h.session("busy", 0, 30)
		check("all three", "claude_usage_cache", "claude_statusline")
		dir = t.TempDir()
		check("the plugin beside the cache", "claude_usage_cache", "claude_statusline")
	}
}

// A relay that fails says so, unless another source has a reading.
func TestABrokenRelayIsNamed(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	h.relayed(dir, testClaudeSource, time.Minute, 20)
	h.cachedWeek(time.Hour, 30)
	file := filepath.Join(claudeRelayDir(dir), testClaudeSource.ID()+".json")
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now); got.Code != "relay_invalid" {
		t.Errorf("a broken relay: %+v", got)
	}
	if err := os.WriteFile(file, []byte(`{"source":"another"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now); got.Code != "relay_scope_mismatch" {
		t.Errorf("the relay of another: %+v", got)
	}
	h.cachedWeek(time.Minute, 30)
	if got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now); got.Code != "" || len(got.Samples) != 1 {
		t.Errorf("with a new cache: %+v", got)
	}
	if got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now.Add(meter.WindowTTL)); got.Code != "relay_scope_mismatch" {
		t.Errorf("once the cache is old: %+v", got)
	}
}

// A relay that was read under one login says nothing of the next one.
func TestTheRelayOfAnotherLoginIsNotTaken(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	named := testClaudeSource
	named.Account = "work"
	for _, source := range []Source{testClaudeSource, named} {
		h.login(testOrganization)
		h.relayed(dir, source, time.Minute, 90)
		h.login("another")
		if got := readClaudeQuota(dir, source, h.projects(), "", h.now); got.Code != "relay_stale" || len(got.Samples) != 0 {
			t.Errorf("%s under another login: %+v", source.Account, got)
		}
		h.session("busy", 2*time.Minute, 10)
		if got := readClaudeQuota(dir, source, h.projects(), "", h.now); len(got.Samples) != 1 || *got.Samples[0].Used != 10 || got.Samples[0].Account != source.claudeAccount("org-"+meter.Hash("another")) {
			t.Errorf("%s beside what the login read: %+v", source.Account, got)
		}
		h.relayed(dir, source, 0, 95)
		if got := ReadClaude(dir, source, h.now); len(got.Samples) != 1 || *got.Samples[0].Used != 95 {
			t.Errorf("%s once the login has a relay of its own: %+v", source.Account, got)
		}
		if err := os.RemoveAll(filepath.Join(h.path, "plugins")); err != nil {
			t.Fatal(err)
		}
	}
}

// A capture from before logins were noted keeps the name of its folder, and
// stands back once something else knows the login.
func TestARelayWithoutALogin(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	h.write(h.path+".json", map[string]any{})
	h.relayed(dir, testClaudeSource, time.Minute, 20)
	h.login(testOrganization)
	if got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now); len(got.Samples) != 1 || got.Samples[0].Account != "claude-p" {
		t.Errorf("alone: %+v", got)
	}
	h.cachedWeek(5*time.Minute, 10)
	if got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now); len(got.Samples) != 1 || got.Samples[0].Account != testOrganizationAccount() || *got.Samples[0].Used != 10 {
		t.Errorf("beside the cache: %+v", got)
	}
	h.relayed(dir, testClaudeSource, 0, 20) // the same window, now with its login
	got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now)
	if len(got.Samples) != 1 || got.Samples[0].Account != testOrganizationAccount() || *got.Samples[0].Used != 20 || !got.Samples[0].AsOf.Equal(h.now.Add(-time.Minute)) {
		t.Errorf("once it is named: %+v", got)
	}
}

// Only /usage renews the cache, while an answer renews the other sources. So
// each of them has its own words for what to wait for.
func TestWhatAnOldReadingWaitsFor(t *testing.T) {
	read := func(h claudeHome, dir string) string {
		return readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now).Code
	}
	h, dir := newClaudeHome(t), t.TempDir()
	if got := read(h, dir); got != "relay_missing" {
		t.Error("nothing at all:", got)
	}
	h.cachedWeek(time.Hour, 30)
	if got := read(h, dir); got != "claude_cache_stale" {
		t.Error("an old cache:", got)
	}
	h.relayed(dir, testClaudeSource, time.Hour, 20)
	if got := read(h, dir); got != "relay_stale" {
		t.Error("an old relay:", got)
	}
	h.session("yesterday", 20*time.Hour, 97)
	if got := read(h, t.TempDir()); got != "relay_stale" {
		t.Error("an idle plugin:", got)
	}
}

// Whoever keeps the readings has to hear of a new login at once, also when it
// has none so far.
func TestEveryResultNamesTheLogin(t *testing.T) {
	named := testClaudeSource
	named.Account = "work"
	for _, source := range []Source{testClaudeSource, named} {
		h, dir := newClaudeHome(t), t.TempDir()
		check := func(code, subject string) {
			t.Helper()
			if got := readClaudeQuota(dir, source, h.projects(), "", h.now); got.Code != code || got.Subject != subject {
				t.Errorf("%s: %q of %q, want %q of %q", source.Account, got.Code, got.Subject, code, subject)
			}
		}
		h.write(h.path+".json", map[string]any{})
		check("relay_missing", "")
		h.login(testOrganization)
		check("relay_missing", testOrganizationAccount())
		h.cachedWeek(time.Hour, 30)
		check("claude_cache_stale", testOrganizationAccount())
		h.relayed(dir, source, time.Minute, 20)
		check("", testOrganizationAccount())
		h.login("another")
		check("relay_stale", "org-"+meter.Hash("another"))
		h.write(h.path+".json", map[string]any{})
		check("", "")
	}
}

// While the login cannot be read, the last one that was known decides whose
// relay counts.
func TestThePinStandsInForALoginThatCannotBeRead(t *testing.T) {
	another := "org-" + meter.Hash("another")
	for binding, account := range map[string]string{"claude-p": testOrganizationAccount(), "work": "work", another: testOrganizationAccount()} {
		h, dir, source := newClaudeHome(t), t.TempDir(), testClaudeSource
		source.Account = binding
		h.relayed(dir, source, time.Minute, 90)
		check := func(when, pin, code string) {
			t.Helper()
			got := readClaudeQuota(dir, source, h.projects(), pin, h.now)
			if got.Code != code || (len(got.Samples) == 1) != (code == "") || code == "" && got.Samples[0].Account != account {
				t.Errorf("%s, %s, with the pin %q: %+v", binding, when, pin, got)
			}
		}
		check("the login itself", another, "")
		if err := os.WriteFile(h.path+".json", []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		check("half a record", another, "relay_stale")
		check("half a record", testOrganizationAccount(), "")
		check("half a record", "", "")
	}
}
