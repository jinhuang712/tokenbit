package index

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// loginResult is what a folder of Claude Code tells of the login that it uses.
func loginResult(src quota.Source, login string, windows ...int64) *quota.Result {
	if src.Unnamed() {
		src.Account = login
	}
	now, res := time.Now().UTC(), quota.Result{Subject: login, Code: "relay_stale"}
	for _, minutes := range windows {
		res.Code = ""
		res.Samples = append(res.Samples, src.Sample("claude", now, now.Add(4*time.Hour), minutes, 40))
	}
	return &res
}

// Two logins of one folder have the same name if the owner chose it. So nothing
// of the earlier one may stay beside the first result of the next one, even if
// that has no reading. Without a custom name, each login already lives under
// its own organization row, so its history stays intact.
func TestANewLoginBeginsWithoutTheReadingsOfTheLast(t *testing.T) {
	for _, tc := range []struct {
		name          string
		login         string
		windows       []int64
		named, folder []string // what is kept under the name of the owner, and without one
	}{
		{"the same login, one window", "org-a", []int64{300}, []string{"work 10080", "work 300"}, []string{"org-a 10080", "org-a 300"}},
		{"a login that cannot be read", "", nil, []string{"work 10080", "work 300"}, []string{"org-a 10080", "org-a 300"}},
		{"another login, one window", "org-b", []int64{300}, []string{"work 300"}, []string{"org-a 10080", "org-a 300", "org-b 300"}},
		{"another login, no reading", "org-b", nil, nil, []string{"org-a 10080", "org-a 300"}},
	} {
		for _, name := range []string{"work", ""} {
			db := database(t)
			roots, src := quotaFixture(t, db, "claude")
			src.Account = "claude-" + src.Profile
			kept := tc.folder
			if name != "" {
				src.Account, kept = name, tc.named
			}
			other := quota.Source{Client: "claude", Profile: "q", Account: src.Account, Subscription: "claude"}
			if err := errors.Join(db.saveQuota(t.Context(), quotaBinding{Source: src, Enabled: true}, nil), db.saveQuota(t.Context(), quotaBinding{Source: other}, loginResult(other, "org-a", 300).Samples)); err != nil {
				t.Fatal(err)
			}
			followLogins(t, db, roots, loginResult(src, "org-a", 300, 10080), loginResult(src, tc.login, tc.windows...))
			if got := readAccounts(t, db, src); !slices.Equal(got, kept) {
				t.Errorf("%s, under the name %q: %q", tc.name, name, got)
			}
			if got := readAccounts(t, db, other); len(got) != 1 {
				t.Errorf("%s: another folder has %q", tc.name, got)
			}
		}
	}
}

// followLogins has the runner read one result after another.
func followLogins(t *testing.T, db *Store, roots []Root, results ...*quota.Result) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel() // This observer is done before the next login scenario starts.
	actions := make(chan QuotaAction)
	var next atomic.Pointer[quota.Result]
	next.Store(results[0])
	fetch := func(quota.Source, context.Context, string, string, string) quota.Result { return *next.Load() }
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{roots: roots, actions: actions, fetch: fetch})
	for _, one := range results {
		next.Store(one)
		triggerQuotaRefresh(t, ctx, actions, "the refresh did not end")
	}
}

// The login is on record to notice another one, and for nobody to see.
func TestTheLoginOfANamedAccountStaysInside(t *testing.T) {
	db := database(t)
	roots, src := quotaFixture(t, db, "claude")
	src.Account = "work"
	if err := db.saveQuota(t.Context(), quotaBinding{Source: src, Enabled: true, Renew: true}, nil); err != nil {
		t.Fatal(err)
	}
	followLogins(t, db, roots, loginResult(src, "org-a", 300), loginResult(src, "org-b", 300), loginResult(src, ""))
	all, err := db.bindings(t.Context())
	if err != nil || len(all) != 1 || all[0].Pin != "org-b" || all[0].Renew {
		t.Fatalf("on record: %v %+v", err, all)
	}
	for _, command := range []string{"windows", "status"} {
		r, err := db.Query(t.Context(), Request{Command: command, Now: time.Now().UTC()})
		if err != nil {
			t.Fatal(err)
		}
		if data, err := json.Marshal(r); err != nil || strings.Contains(string(data), "org-") {
			t.Errorf("%s: %v %s", command, err, data)
		}
	}
	// A binding that knows no login says nothing of the one on record.
	before := readAccounts(t, db, src)
	if err := db.saveQuota(t.Context(), quotaBinding{Source: src, Enabled: true}, nil); err != nil {
		t.Fatal(err)
	}
	if got := readAccounts(t, db, src); len(before) != 1 || !slices.Equal(got, before) {
		t.Errorf("%q, and then %q", before, got)
	}
}

// For a while the readings of a named account went by its login. These go with
// the first reading under its name, and those of anybody else stay.
func TestANamedAccountTakesOverTheRowsOfItsLogin(t *testing.T) {
	src := quota.Source{Client: "claude", Profile: "p", Account: "work", Subscription: "claude"}
	other := quota.Source{Client: "claude", Profile: "q", Account: "home", Subscription: "claude"}
	of := func(src quota.Source, account string) []meter.Sample {
		src.Account = account
		return loginResult(src, "", 300, 10080).Samples
	}
	for _, tc := range []struct {
		pin     string
		reading []meter.Sample
		kept    []string
	}{
		{"org-a", of(src, "work"), []string{"org-z 10080", "org-z 300", "work 10080", "work 300"}},
		{"org-a", nil, []string{"org-a 10080", "org-a 300", "org-z 10080", "org-z 300"}},
		{"", of(src, "work"), []string{"org-a 10080", "org-a 300", "org-z 10080", "org-z 300", "work 10080", "work 300"}},
	} {
		db := database(t)
		save := func(b quotaBinding, samples []meter.Sample) {
			t.Helper()
			if err := db.saveQuota(t.Context(), b, samples); err != nil {
				t.Fatal(err)
			}
		}
		save(quotaBinding{Source: other}, of(other, "org-a"))
		save(quotaBinding{Source: src}, of(src, "org-z"))
		save(quotaBinding{Source: src}, of(src, "org-a"))
		save(quotaBinding{Source: src, Pin: tc.pin}, tc.reading)
		if got := readAccounts(t, db, src); !slices.Equal(got, tc.kept) {
			t.Errorf("pin %q, %d readings: %q", tc.pin, len(tc.reading), got)
		}
		if got := readAccounts(t, db, other); !slices.Equal(got, []string{"org-a 10080", "org-a 300"}) {
			t.Errorf("another folder has %q", got)
		}
	}
}

// A binding to one login has rows of others beside its own, and none of them
// stands for another.
func TestABindingToALoginDropsNoOther(t *testing.T) {
	db := database(t)
	src := quota.Source{Client: "claude", Profile: "p", Account: "org-a", Subscription: "claude"}
	for _, account := range []string{"org-b", "org-a"} {
		reading := src
		reading.Account = account
		if err := db.saveQuota(t.Context(), quotaBinding{Source: src, Pin: "org-b"}, loginResult(reading, "", 300, 10080).Samples); err != nil {
			t.Fatal(err)
		}
	}
	if got := readAccounts(t, db, src); !slices.Equal(got, []string{"org-a 10080", "org-a 300", "org-b 10080", "org-b 300"}) {
		t.Errorf("%q", got)
	}
}

// claudeFolder is a folder of Claude Code with a status line that is connected.
type claudeFolder struct {
	t     *testing.T
	db    *Store
	home  string
	roots []Root
	src   quota.Source
}

func newClaudeFolder(t *testing.T, account string) claudeFolder {
	t.Helper()
	f := claudeFolder{t: t, db: database(t), home: filepath.Join(t.TempDir(), ".claude")}
	projects := filepath.Join(f.home, "projects")
	if err := os.MkdirAll(projects, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := canonicalRoot(projects)
	if err != nil {
		t.Fatal(err)
	}
	f.roots = []Root{{"claude", root}}
	f.src = quota.Source{Client: "claude", Profile: profileID("claude", root), Account: account, Subscription: "claude"}
	status := Status{Sources: []Source{{Client: "claude", Profile: f.src.Profile, Status: "ready"}}}
	if err := errors.Join(f.db.commit(t.Context(), nil, status, meter.Preferences{}, false), f.db.saveQuota(t.Context(), quotaBinding{Source: f.src, Enabled: true}, nil)); err != nil {
		t.Fatal(err)
	}
	return f
}

// login writes the record of a login that used some of its five hours.
func (f claudeFolder) login(organization string, used float64) {
	f.t.Helper()
	now := time.Now().UTC()
	record := fmt.Sprintf(`{"oauthAccount":{"accountUuid":"one","organizationUuid":%q},"cachedUsageUtilization":{"fetchedAtMs":%d,"accountUuid":"one","utilization":{"five_hour":{"utilization":%v,"resets_at":%q}}}}`,
		organization, now.UnixMilli(), used, now.Add(2*time.Hour).Format(time.RFC3339))
	f.record(record)
}

func (f claudeFolder) record(data string) {
	f.t.Helper()
	if err := os.WriteFile(f.home+".json", []byte(data), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// relay has a status line pass on what it was told some time ago.
func (f claudeFolder) relay(ago time.Duration) {
	f.t.Helper()
	transcript, at := filepath.Join(f.roots[0].Path, "s.jsonl"), time.Now().UTC().Add(-ago)
	limits := fmt.Sprintf(`{"five_hour":{"used_percentage":80,"resets_at":%d},"seven_day":{"used_percentage":70,"resets_at":%d}}`, at.Add(3*time.Hour).Unix(), at.Add(48*time.Hour).Unix())
	if err := os.WriteFile(transcript, nil, 0o600); err != nil {
		f.t.Fatal(err)
	}
	if _, err := quota.CaptureClaude(f.db.dir, f.src, f.roots[0].Path, strings.NewReader(fmt.Sprintf(`{"transcript_path":%q,"rate_limits":%s}`, transcript, limits)), at); err != nil {
		f.t.Fatal(err)
	}
}

// A record that is half written names no login for a moment. What the status
// line passed on under the earlier login does not come back for that.
func TestALoginThatCannotBeReadKeepsTheEarlierOneOut(t *testing.T) {
	first, second := "org-"+meter.Hash("first"), "org-"+meter.Hash("second")
	both := []string{first + " 10080", first + " 300", second + " 300"}
	slices.Sort(both)
	for _, tc := range []struct {
		account string
		kept    []string
	}{{"work", []string{"work 300"}}, {first, both}, {second, both}} {
		for _, ago := range []time.Duration{0, meter.WindowTTL + time.Minute} {
			f := newClaudeFolder(t, tc.account)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			actions := make(chan QuotaAction)
			f.login("first", 80)
			f.relay(0)
			startQuotaObserver(t, ctx, cancel, f.db, quotaOptions{roots: f.roots, actions: actions, fetch: quota.Source.Read})
			triggerQuotaRefresh(t, ctx, actions, "the first login was not read")
			if err := os.RemoveAll(filepath.Join(f.db.dir, "quota-relay")); err != nil {
				t.Fatal(err)
			}
			f.relay(ago)
			f.login("second", 5)
			triggerQuotaRefresh(t, ctx, actions, "the second login was not read")
			f.record("{")
			triggerQuotaRefresh(t, ctx, actions, "the broken record was not read")

			all, err := f.db.bindings(t.Context())
			if err != nil || len(all) != 1 || all[0].Pin != second || all[0].Code != "relay_stale" {
				t.Fatalf("%s, a relay from %s ago: %v %+v", tc.account, ago, err, all)
			}
			if got := readAccounts(t, f.db, f.src); !slices.Equal(got, tc.kept) {
				t.Errorf("%s, a relay from %s ago: %q", tc.account, ago, got)
			}
		}
	}
}

// slowInput ends some time after it began, and says when.
type slowInput struct {
	io.Reader
	ended time.Time
}

func (r *slowInput) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil {
		time.Sleep(5 * time.Millisecond)
		r.ended = time.Now()
	}
	return n, err
}

// A status line that takes its time to arrive is no older than its end, or a
// quick one that began later would lose against it.
func TestAStatusLineIsAsOldAsTheEndOfItsInput(t *testing.T) {
	db := database(t)
	roots, src := quotaFixture(t, db, "claude")
	path := filepath.Join(roots[0].Path, "s.jsonl")
	if err := errors.Join(os.WriteFile(path, nil, 0o600), db.saveQuota(t.Context(), quotaBinding{Source: src, Enabled: true}, nil)); err != nil {
		t.Fatal(err)
	}
	input := &slowInput{Reader: strings.NewReader(fmt.Sprintf(`{"transcript_path":%q,"rate_limits":{"five_hour":{"used_percentage":22,"resets_at":%d}}}`, path, time.Now().Add(time.Hour).Unix()))}
	if _, err := db.ClaudeStatus(t.Context(), roots, src.Account, src.Profile, input); err != nil {
		t.Fatal(err)
	}
	if got := quota.ReadClaude(db.dir, src, time.Now().UTC()).Samples; len(got) != 1 || got[0].AsOf.Before(input.ended) {
		t.Errorf("the input ended at %s: %+v", input.ended, got)
	}
}
