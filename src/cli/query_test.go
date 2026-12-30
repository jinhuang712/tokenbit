package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/pages"
)

func TestParse(t *testing.T) {
	now := time.Date(2026, 1, 5, 12, 0, 0, 0, time.Local)
	for _, cmd := range []string{"economics --billing-cycle -1", "economics --client codex", "economics --from 2026-02-01", "economics --billing-cycle 1 --from 2026-01-02 --until 2026-01-03", "economics --billing-cycle 0 --from 2026-01-02 --until 2026-01-03", "economics --from 2026-01-02T11:22:33.00005Z --until 2026-01-04", "economics --go-model glm-5.3", "economics --go-plan go --go-model nope --account personal", "usage --until 2026-01-05 --from 2026-01-06", "windows --session xx", "activity --group-by fake", "usage --client not-a-client", "report --week -1", "status --refresh", "usage --from 2025-02-29", "usage --limit -1", "usage --sort name", "models --limit 5"} {
		if _, err := parse(strings.Fields(cmd), now); err == nil {
			t.Errorf("accepted %s", cmd)
		}
	}
	if q, err := parse([]string{"economics", "--billing-cycle", "120"}, now); err != nil || q.BillingCycle != index.MaxBillingCycleOffset {
		t.Error(q.BillingCycle, err)
	}
	r, err := parse([]string{"report", "--json"}, now)
	if err != nil || !r.From.Equal(index.Midnight(now)) || !r.Until.Equal(now) {
		t.Fatal(r, err)
	}
	q := pages.Request(pages.Selection{Page: "report"}, now)
	if !r.From.Equal(*q.From) || !r.Until.Equal(*q.Until) {
		t.Fatal("report periods diverge")
	}
}
func TestOfflineProcess(t *testing.T) {
	if os.Getenv("TB_CHILD_QUERY") == "1" {
		for i, v := range os.Args {
			if v == "--" {
				os.Exit(query(os.Args[i+1:]))
			}
		}
		os.Exit(2)
	}
	dir := t.TempDir()
	t.Setenv("TOKENBIT_DATA_DIR", dir)
	run := func(args ...string) index.Report {
		t.Helper()
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestOfflineProcess$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "TB_CHILD_QUERY=1")
		data, err := cmd.Output()
		if err != nil {
			t.Fatalf("child %v: %v %s", args, err, data)
		}
		if strings.Contains(string(data), "example-private") || strings.Contains(string(data), dir) {
			t.Fatal("leaked raw metadata")
		}
		var report index.Report
		if err = json.Unmarshal(data, &report); err != nil {
			t.Fatal(err)
		}
		return report
	}
	run("--help", "--json")
	if _, err := os.Stat(filepath.Join(dir, "usage-v2.db")); !os.IsNotExist(err) {
		t.Fatal("help created index")
	}
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../testdata/codex/sessions/sample.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	b = []byte(strings.Replace(string(b), `"id":"example"`, `"id":"example-private","cwd":"/example-private","creator_account_id":"example-private"`, 1))
	path := filepath.Join(source, "sessions", "example-private.jsonl")
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	collect := func(reopen bool) {
		db, err := index.Open(dir, true)
		if err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
		defer stop()
		err = db.Observe(ctx, []index.Root{{Client: "codex", Path: source}}, nil, nil, func() {
			if reopen {
				reopen = false
				return
			}
			stop()
		})
		if ctx.Err() != context.Canceled || err != context.Canceled {
			t.Fatal(err)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	collect(false)
	e := run("economics", "--from", "2026-01-01", "--until", "2026-01-02", "--json")
	if e.Economics == nil || e.Economics.Basis != "custom" || e.Totals.Total != 41103 || len(e.Windows) != 0 {
		t.Fatal(e)
	}
	models := run("models", "--json", "--from", "2026-01-01", "--until", "2026-01-02")
	if models.Revision != e.Revision || models.Totals.Total != 41103 || len(models.Models) != 1 ||
		models.Models[0].TimingStatus != "no_timing_evidence" || models.Models[0].Codex != nil || models.Models[0].Estimate != nil {
		t.Fatal(models.Models)
	}
	a := run("usage", "--json")
	if len(a.Sessions) != 1 || a.Totals.Total != 41103 {
		t.Fatal(a.Totals)
	}
	after := append(b, []byte(`{"timestamp":"2026-01-01T13:00:10Z","type":"token_usage_record","payload":{"response_id":"unique","usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}`+"\n")...)
	if err = os.WriteFile(path, after, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", source)
	d := run("usage", "--session", a.Sessions[0].ID, "--json")
	if d.Revision != a.Revision || d.Totals.Total != 41103 || len(d.Events) != 2 {
		t.Fatal(d.Totals)
	}
	collect(true)
	r := run("usage", "--json")
	if r.Totals.Total != 41108 || r.Totals.Denominator != 40788 {
		t.Fatal(r.Totals)
	}
	ro, err := index.Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	now := time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC)
	live, err := ro.Query(t.Context(), index.Request{Desktop: true, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	from := index.Midnight(now)
	live.Filter.From = &from
	live.Filter.Until = &now
	screen := pages.NewScreen(pages.Selection{}, live, now)
	if screen.Total.Token != r.Totals.Total || *screen.Total.Hit != *r.CacheHit {
		t.Fatal(screen.Total)
	}
}

// The clients of adapters are asked for like any other, installed or not.
func TestClientFilterTakesExtensions(t *testing.T) {
	now := time.Now()
	for _, command := range []string{"usage", "activity", "models", "report", "windows"} {
		for client, want := range map[string]bool{
			"ext.acme.app": true, "claude": true, "antigravity-cli": true,
			"bogus": false, "ext.acme": false, "ext.acme.app.x": false, "ext.acme:app": false, "ext.Acme.app": false,
		} {
			q, err := parse([]string{command, "--client", client}, now)
			if (err == nil) != want || want && q.Client != client {
				t.Errorf("%s --client %s: %v", command, client, err)
			}
			if why, ok := errors.AsType[cliArgError](err); err != nil && (!ok || why.reason != "unknown client") {
				t.Errorf("%s --client %s says %+v", command, client, why)
			}
		}
	}
}
func TestLocalMidnightVsUTC(t *testing.T) {
	zone := time.FixedZone("UTC+05:30", 19800)
	start := time.Date(2026, 2, 2, 0, 0, 0, 0, zone)
	end := start.Add(time.Hour)
	old := time.Local
	time.Local = zone
	defer func() { time.Local = old }()
	r := index.Report{Filter: index.Filter{From: &start, Until: &end}}
	for i, m := range []int{-15, 0} {
		g := index.Group{Last: start.Add(time.Duration(m) * time.Minute).UTC()}
		g.Total = int64(i + 1)
		r.Days = append(r.Days, g)
	}
	v := pages.NewScreen(pages.Selection{}, r, end)
	if v.Days[82].Total != 1 || v.Days[83].Total != 2 {
		t.Fatal("mixed days")
	}
}
func TestDesktopAndAgentFilters(t *testing.T) {
	now := time.Now()
	for _, s := range []pages.Selection{{Subscription: "claude"}, {Page: "models", Subscription: "claude"}, {Page: "report", Subscription: "claude", Week: 2}} {
		if q := pages.Request(s, now); q.Subscription != "claude" || !q.Inferred {
			t.Fatal("lost scope", s)
		}
	}
	q, err := parse([]string{"usage", "--account", "unknown", "--profile", "P", "--group-by", "creator", "--account-basis", "creator_only"}, now)
	if err != nil || q.Account != "unknown" || q.AccountBasis != "creator_only" || q.Group != "creator" || q.Profile != "P" {
		t.Fatal(q, err)
	}
	w, err := parse([]string{"windows", "--account", "A"}, now)
	if err != nil || w.Account != "A" {
		t.Fatal(w, err)
	}
}

// In Chile some days begin at one. A typed date means that hour, so that what
// was paid on the billing day belongs to the cycle that begins with it.
func TestDatesOfDaysWithoutAMidnight(t *testing.T) {
	zone, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Local
	time.Local = zone
	defer func() { time.Local = old }()
	begins := time.Date(2025, 9, 7, 1, 0, 0, 0, zone)
	for raw, now := range map[string]time.Time{"today": begins.Add(9 * time.Hour), "yesterday": begins.Add(33 * time.Hour), "2025-09-07": begins.Add(300 * time.Hour)} {
		if got, err := parseTimeBound(raw, "usage", now); err != nil || !got.Equal(begins) {
			t.Error(raw, got, err)
		}
	}
	dir := t.TempDir()
	runSettings(t, dir, []settingStep{
		{"billing set --subscription claude --day 7", `"after":{"claude":7}`},
		{"payment add --subscription claude --at 2025-09-07 --usd 200", `"usd":200`},
	})
	db, err := index.Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	if err := db.Observe(ctx, nil, nil, nil, stop); ctx.Err() == nil {
		t.Fatal(err)
	}
	for cycle, paid := range []float64{200, 0} {
		r, err := db.Query(t.Context(), index.Request{Command: "economics", Now: begins.AddDate(0, 0, 13), BillingCycle: cycle, Subscription: "claude"})
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Paid; (got == nil) != (paid == 0) || got != nil && *got != paid {
			t.Errorf("%d cycles back, from %v: %+v", cycle, r.Filter.From, r.Payments)
		}
	}
}
