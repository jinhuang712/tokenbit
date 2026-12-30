package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

func TestCLIContractsEndToEnd(t *testing.T) {
	emptyDir := t.TempDir()
	indexedDir := buildIndexedTestDir(t)

	verifyCLIHelpAndErrors(t, emptyDir)
	verifyCLIIndexedQueries(t, indexedDir)
	verifyCLIClaudeStatusline(t, emptyDir)
}

type cliRunResult struct {
	code   int
	stdout string
	stderr string
}

func runCLIForTest(t *testing.T, dataDir string, args ...string) cliRunResult {
	t.Helper()
	t.Setenv("TOKENBIT_DATA_DIR", dataDir)
	var out, errBuf bytes.Buffer
	code := runQuery(t.Context(), args, &out, &errBuf)
	return cliRunResult{code: code, stdout: out.String(), stderr: errBuf.String()}
}

func buildIndexedTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	indexSample(t, dir)
	return dir
}

// indexSample reads the sample log with the settings that dir holds.
func indexSample(t *testing.T, dir string) {
	t.Helper()
	src := t.TempDir()
	sessions := filepath.Join(src, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(sessions)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	sample, err := os.ReadFile("../testdata/codex/sessions/sample.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("sample.jsonl", sample, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := index.Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	defer stop()
	err = db.Observe(ctx, []index.Root{{Client: "codex", Path: src}}, nil, nil, stop)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("observe: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func verifyCLIHelpAndErrors(t *testing.T, emptyDir string) {
	t.Helper()
	res := runCLIForTest(t, emptyDir, "usage", "--help")
	if res.code != exitOK || res.stderr != "" || !strings.Contains(res.stdout, `"command":"usage"`) {
		t.Fatalf("usage --help: %+v", res)
	}
	res = runCLIForTest(t, emptyDir, "--json", "help", "economics")
	if res.code != exitOK || res.stderr != "" || !strings.Contains(res.stdout, `"command":"economics"`) {
		t.Fatalf("--json help economics: %+v", res)
	}
	res = runCLIForTest(t, emptyDir, "help")
	for _, source := range []string{"claude_cache_stale: open /usage", "claude-super-statusline", "tokenbit claude-statusline", "merges it with the Claude Code readings of the same organization"} {
		if res.code != exitOK || !strings.Contains(res.stdout, source) {
			t.Fatalf("help does not name %q: %+v", source, res)
		}
	}
	res = runCLIForTest(t, emptyDir, "usage", "--json=false")
	if res.code != exitInvalidArg || !strings.Contains(res.stdout, `"invalid_arguments"`) || !strings.Contains(res.stderr, "--json=false") {
		t.Fatalf("usage --json=false: %+v", res)
	}
	res = runCLIForTest(t, emptyDir, "status")
	if res.code != exitError || !strings.Contains(res.stdout, `"not_indexed"`) || strings.Contains(res.stderr, emptyDir) {
		t.Fatalf("status unindexed: %+v", res)
	}
}

func verifyCLIIndexedQueries(t *testing.T, indexedDir string) {
	t.Helper()
	res := runCLIForTest(t, indexedDir, "--json", "usage", "--group-by", "total")
	if res.code != exitOK || res.stderr != "" {
		t.Fatalf("leading --json usage: %+v", res)
	}
	var report index.Report
	if err := json.Unmarshal([]byte(res.stdout), &report); err != nil {
		t.Fatalf("decode usage: %v (%s)", err, res.stdout)
	}
	if report.Totals.Total != 41103 || report.Version != schemaVersion {
		t.Fatalf("unexpected totals: %+v", report.Totals)
	}
	missing := runCLIForTest(t, indexedDir, "usage", "--session", "does-not-exist")
	if missing.code != exitError || !strings.Contains(missing.stdout, `"session_not_found"`) || strings.Contains(missing.stderr, "does-not-exist") {
		t.Fatalf("missing session: %+v", missing)
	}
}

func TestEconomicsOfAnEarlierBillingCycle(t *testing.T) {
	dir := t.TempDir()
	runSettings(t, dir, []settingStep{{"billing set --subscription chatgpt --day 12", `"chatgpt":12`}})
	indexSample(t, dir)
	for back, want := range map[string]any{"0": nil, "2": 2.0} { // left out for the current one
		res := runCLIForTest(t, dir, "economics", "--subscription", "chatgpt", "--billing-cycle", back)
		var doc struct{ Economics map[string]any }
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil || res.code != exitOK {
			t.Fatalf("%v: %+v", err, res)
		}
		e := doc.Economics
		if e["period_basis"] != "billing_cycle" || e["billing_day"] != 12.0 || e["previous_billing_cycles"] != want {
			t.Errorf("%s billing cycles back: %v", back, e)
		}
	}
}

func verifyCLIClaudeStatusline(t *testing.T, emptyDir string) {
	t.Helper()
	t.Setenv("TOKENBIT_DATA_DIR", emptyDir)
	secret := "top-secret-stdin-payload"
	var out, errBuf bytes.Buffer
	rc := runClaudeStatus(t.Context(), nil, strings.NewReader(secret), &out, &errBuf)
	if rc != exitInvalidArg || out.Len() != 0 || errBuf.Len() != 0 {
		t.Fatalf("claude-statusline missing args: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	rc = runClaudeStatus(t.Context(), []string{"--profile", "p1", "--account", "a1"}, strings.NewReader(secret), &out, &errBuf)
	if rc != exitError || out.Len() != 0 || strings.Contains(errBuf.String(), secret) || strings.Contains(errBuf.String(), emptyDir) {
		t.Fatalf("claude-statusline unindexed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
	// Pre-canceled context against an open store returns exitCanceled (130).
	indexed := buildIndexedTestDir(t)
	t.Setenv("TOKENBIT_DATA_DIR", indexed)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	out.Reset()
	errBuf.Reset()
	rc = runClaudeStatus(canceled, []string{"--profile", "p1", "--account", "a1"}, strings.NewReader(secret), &out, &errBuf)
	if rc != exitCanceled || out.Len() != 0 || errBuf.Len() != 0 {
		t.Fatalf("claude-statusline canceled: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
}
