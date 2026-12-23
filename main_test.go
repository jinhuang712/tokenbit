package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestParse(t *testing.T) {
	now := time.Date(2026, 1, 5, 12, 0, 0, 0, time.Local)
	for _, cmd := range []string{"economics --cycle -1", "economics --client codex", "economics --from 2026-02-01", "economics --cycle 1 --from 2026-01-02 --until 2026-01-03", "economics --from 2026-01-02T11:22:33.00005Z --until 2026-01-04", "economics --go-model glm-5.3", "economics --go-plan go --go-model nope --account personal", "usage --until 2026-01-05 --from 2026-01-06", "windows --session xx", "activity --group-by fake", "usage --client not-a-client", "report --week -1", "status --refresh", "usage --from 2025-02-29", "usage --limit -1", "usage --sort name", "models --limit 5"} {
		if _, err := parse(strings.Fields(cmd), now); err == nil {
			t.Errorf("accepted %s", cmd)
		}
	}
	r, err := parse([]string{"report", "--json"}, now)
	if err != nil || !r.From.Equal(midnight(now)) || !r.Until.Equal(now) {
		t.Fatal(r, err)
	}
	q := screenRequest(selection{Page: "report"}, now)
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
	b, err := os.ReadFile("examples/codex/sessions/sample.jsonl")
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
	from := midnight(now)
	live.Filter.From = &from
	live.Filter.Until = &now
	screen := toScreen(selection{}, live, now)
	if screen.Total.Token != r.Totals.Total || *screen.Total.Hit != *r.CacheHit {
		t.Fatal(screen.Total)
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
	v := toScreen(selection{}, r, end)
	if v.Days[82].Total != 1 || v.Days[83].Total != 2 {
		t.Fatal("mixed days")
	}
}
func TestDesktopAndAgentFilters(t *testing.T) {
	now := time.Now()
	for _, s := range []selection{{Subscription: "claude"}, {Page: "models", Subscription: "claude"}, {Page: "report", Subscription: "claude", Week: 2}} {
		if q := screenRequest(s, now); q.Subscription != "claude" || !q.Inferred {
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
func TestQuotaScreenNamesThePool(t *testing.T) {
	now := time.Now()
	used := float64(10)
	sample := meter.Sample{Client: "antigravity-cli", Account: "agy-current", Subscription: "google-ai-ultra", Origin: "agy_usage", AsOf: now, Minutes: 300, Pool: "claude-gpt", Used: &used}
	r := index.Report{Filter: index.Filter{From: &now, Until: &now}, Windows: []meter.Window{meter.Forecast([]meter.Sample{sample}, time.Time{}, now)}}
	v := toScreen(selection{}, r, now)
	a := v.Windows[0]
	if a.Remaining == nil || *a.Remaining != 90 || !a.Reset.IsZero() || a.Stale || a.Status != "Claude/GPT · 5 小时" {
		t.Fatal(a)
	}
}
