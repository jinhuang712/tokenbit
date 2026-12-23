package index

import (
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

func names(list []Found) []string {
	var out []string
	for _, one := range list {
		out = append(out, one.Subscription)
	}
	return out
}

func TestFindListsOnlyWhatThisComputerShowsSignsOf(t *testing.T) {
	ago := func(days int) time.Time { return instant.Add(-time.Duration(days) * 24 * time.Hour) }
	used := func(client, connection string, days int) Report {
		return Report{Used: []Use{{client, connection, ago(days)}}}
	}
	for name, tc := range map[string]struct {
		r    Report
		p    meter.Preferences
		want []string
	}{
		"nothing":                   {},
		"a login that was used":     {r: used("claude", "default", 3), want: []string{"claude"}},
		"used long ago":             {r: used("claude", "default", 40)},
		"a key of another provider": {r: used("opencode", "deepseek", 1)},
		"a quota that was read":     {r: Report{Windows: []meter.Window{{Subscription: "chatgpt", AsOf: ago(20)}}}, want: []string{"chatgpt"}},
		"a check that is on":        {r: Report{Quota: []quota.State{{Subscription: "opencode-go", Enabled: true}}}, want: []string{"opencode-go"}},
		"a check that is off":       {r: Report{Quota: []quota.State{{Subscription: "opencode-go"}}}},
		"a day for all plans":       {p: meter.Preferences{BillingDays: map[string]int{"default": 5}}},
		"a plan nobody can find":    {p: meter.Preferences{BillingDays: map[string]int{"zai-coding:one": 5}}, want: []string{"zai-coding"}},
		"an old payment":            {p: meter.Preferences{Payments: []meter.Payment{{Subscription: "claude", At: ago(90)}}}},
		"a rule that has ended":     {p: meter.Preferences{Bindings: []meter.Binding{{Subscription: "claude", Until: ago(1)}}}},
	} {
		tc.r.find(tc.p, instant)
		if got := names(tc.r.Found); !slices.Equal(got, tc.want) {
			t.Errorf("%s: found %q, want %q", name, got, tc.want)
		}
	}
}

func TestFindNamesEverySignInOneOrder(t *testing.T) {
	r := Report{Used: []Use{{"gemini", "default", instant}, {"claude", "default", instant.Add(-time.Hour)}}}
	r.Windows = []meter.Window{{Subscription: "claude", AsOf: instant.Add(-2 * time.Hour)}}
	r.find(meter.Preferences{BillingDays: map[string]int{"another": 1, "claude": 3}}, instant)
	if got := names(r.Found); !slices.Equal(got, []string{"claude", "google-ai-ultra", "another"}) {
		t.Fatal(got)
	}
	if one := r.Found[0]; !slices.Equal(one.Signs, []string{"recorded", "quota_reading", "usage"}) || !one.Last.Equal(instant.Add(-time.Hour)) {
		t.Fatal(one)
	}
}

// An index of an older version does not say when a connection was used, so the
// first scan asks the requests, and the later ones go on from there.
func TestUseIsRememberedAcrossScans(t *testing.T) {
	db := database(t)
	one := event("one", 10, 0)
	one.Connection = "default"
	save(t, db, change{key: "file", state: stream{Client: "claude"}, events: []meter.Event{one}})
	a, err := db.loadScanner(t.Context(), func() {})
	if err != nil {
		t.Fatal(err)
	}
	later := one
	later.ID, later.At = "two", one.At.Add(time.Hour)
	p := &updatePass{scanner: &a, mode: scanFull}
	p.appendBatchChange(stream{}, change{key: "file", state: stream{Client: "claude"}, events: []meter.Event{one, later}})
	if err := p.flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := db.Query(t.Context(), Request{Command: "discover", Now: later.At})
	if err != nil || len(r.Found) != 1 || r.Found[0].Subscription != "claude" || !r.Found[0].Last.Equal(later.At) || r.Used != nil {
		t.Fatal(err, r.Found, r.Used)
	}
	if again, err := db.loadScanner(t.Context(), func() {}); err != nil || !again.used[connectionKey{"claude", "default"}].Equal(later.At) {
		t.Fatal(err, again.used)
	}
}
