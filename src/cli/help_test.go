package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/version"
)

func TestCommandHelpFlagParity(t *testing.T) {
	for cmd := range commandDescriptions {
		doc, ok := commandHelp(cmd)
		if !ok {
			t.Fatalf("missing help doc for %s", cmd)
		}
		docFlags, ok := doc["flags"].(map[string]string)
		if !ok {
			t.Fatalf("missing flags map for %s", cmd)
		}
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		fs.Bool("json", true, "")
		var q index.Request
		q.Command = cmd
		var raw parsedFlags
		var err error
		switch cmd {
		case priceCommand:
			err = bindPriceFlags(fs, "set", &priceFlags{})
		case planCommand:
			err = bindPlanFlags(fs, "set", &planFlags{})
		case versionCommand:
		default:
			err = bindCommandFlags(fs, &q, &raw)
		}
		if err != nil {
			t.Fatalf("bindCommandFlags(%s): %v", cmd, err)
		}
		registered := map[string]bool{}
		fs.VisitAll(func(f *flag.Flag) {
			registered[f.Name] = true
			if docFlags[f.Name] == "" {
				t.Errorf("%s: flag --%s missing from commandHelp", cmd, f.Name)
			}
		})
		for name := range docFlags {
			if !registered[name] {
				t.Errorf("%s: commandHelp documents unregistered flag --%s", cmd, name)
			}
		}
	}
}

func TestHelpExplainsTheBillingCycle(t *testing.T) {
	doc, _ := commandHelp("economics")
	flags, _ := doc["flags"].(map[string]string)
	if text := flags["billing-cycle"]; !strings.Contains(text, "up to 120") {
		t.Error(flags)
	}
	if text, _ := doc["description"].(string); !strings.Contains(text, " --billing-cycle N (0=current)") {
		t.Error(text)
	}
	fields, _ := help["fields"].(map[string]string)
	for _, name := range []string{"period_basis is billing_cycle, calendar_month", "custom", "previous_billing_cycles", "quota_month"} {
		if !strings.Contains(fields["economics"], name) {
			t.Errorf("the help on economics leaves out %s", name)
		}
	}
}

func TestCLITopHelpVariants(t *testing.T) {
	t.Setenv("TOKENBIT_DATA_DIR", t.TempDir())
	for _, args := range [][]string{
		{"help"}, {"--help"}, {"-h"}, {"-help"}, {"--h"}, {"--help=true"},
		{"help", "--json"}, {"--help", "--json"}, {"-h", "--json"},
		{"--json", "help"}, {"--json", "--help"}, {"--json=true", "help"}, {"--json=1", "help"},
	} {
		payload := runHelpCase(t, args)
		if _, ok := payload["commands"].(map[string]any); !ok {
			t.Fatalf("%v: missing commands map", args)
		}
	}
}

func TestCLISubcommandHelpVariants(t *testing.T) {
	t.Setenv("TOKENBIT_DATA_DIR", t.TempDir())
	for cmd := range commandDescriptions {
		for _, args := range [][]string{
			{"help", cmd},
			{"help", cmd, "--json"},
			{"help", "--json", cmd},
			{"--json", "help", cmd},
			{cmd, "--help"},
			{cmd, "-h"},
			{cmd, "--h"},
			{"--json", cmd, "--help"},
			{cmd, "--json", "--help"},
			{cmd, "--help", "--json"},
		} {
			payload := runHelpCase(t, args)
			if payload["command"] != cmd {
				t.Fatalf("%v: got command=%v, want %s", args, payload["command"], cmd)
			}
		}
	}
}

func runHelpCase(t *testing.T, args []string) map[string]any {
	t.Helper()
	var stdout, stderr bytes.Buffer
	rc := runQuery(t.Context(), args, &stdout, &stderr)
	if rc != exitOK {
		t.Fatalf("%v: rc=%d stdout=%s stderr=%s", args, rc, stdout.String(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("%v: unexpected stderr %q", args, stderr.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("%v: invalid JSON: %v", args, err)
	}
	return payload
}

func TestCLIRejectionsAndSanitizedDiagnostics(t *testing.T) {
	secret := "sk-secret-token-value-999"
	cases := [][]string{
		nil,
		{"--json"},
		{"--json=false"},
		{"--json=false", "status"},
		{"status", "--json=false"},
		{"status", "--json=false", "--json"},
		{"status", "--json=0", "--json=true"},
		{"usage", "--json=false", "--help"},
		{"help", "--json=false"},
		{"--help", "--json=false"},
		{"--help=false"},
		{"usage", "--help=false", "--bogus"},
		{"usage", "--h", "--bogus"},
		{"help", secret},
		{"help", "usage", "extra"},
		{"--help", "usage"},
		{"usage", "--help", "--bogus"},
		{"usage", "--help", "--json=false"},
		{"usage", "--" + secret, "--help"},
		{secret},
		{"usage", "--from", "9999-12-31T23:59:59-01:00"},
		{"usage", "--from", "0001-01-01T00:00:00+02:00"},
		{"usage", "--client", secret},
	}
	for _, args := range cases {
		assertInvalidArgResult(t, args, secret)
	}
}

func assertInvalidArgResult(t *testing.T, args []string, secret string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	rc := runQuery(t.Context(), args, &stdout, &stderr)
	if rc != exitInvalidArg {
		t.Fatalf("%v: rc=%d, want %d (stdout=%s stderr=%s)", args, rc, exitInvalidArg, stdout.String(), stderr.String())
	}
	var payload struct {
		Version int    `json:"schema_version"`
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("%v: stdout not valid JSON: %v (%q)", args, err, stdout.String())
	}
	if payload.Version != schemaVersion || payload.Error != "invalid_arguments" {
		t.Fatalf("%v: unexpected payload %+v", args, payload)
	}
	diag := stderr.String()
	if payload.Message == "" || !strings.Contains(diag, payload.Message) {
		t.Fatalf("%v: the reason is missing from standard output: %+v", args, payload)
	}
	if !strings.HasPrefix(diag, "tokenbit: invalid arguments") {
		t.Fatalf("%v: missing diagnostic on stderr: %q", args, diag)
	}
	if strings.Contains(diag, secret) || strings.Contains(stdout.String(), secret) {
		t.Fatalf("%v: leaked argument value in output", args)
	}
}

func TestArgumentErrorsNameTheFlag(t *testing.T) {
	for _, c := range []struct{ args, want string }{
		{"report --week last", "--week does not take this value"},
		{"report --week", "--week needs a value"},
		{"usage --include-inferred=maybe", "--include-inferred does not take this value"},
		{"usage --nope", "unknown flag"},
		{"usage --private-value=1", "unknown flag"},
		{"plan set --plan", "--plan needs a value"},
		{"economics --cycle 1", "unknown flag"},
		{"economics --billing-cycle 121", "--billing-cycle out of range"},
		{"economics --billing-cycle 1 --from 2026-01-02 --until 2026-01-03", "cannot combine with --billing-cycle"},
	} {
		var out, diag bytes.Buffer
		if rc := runQuery(t.Context(), strings.Fields(c.args), &out, &diag); rc != exitInvalidArg || !strings.Contains(out.String(), c.want) || strings.Contains(out.String(), "private") {
			t.Errorf("%s: rc=%d %s, want %q", c.args, rc, out.String(), c.want)
		}
	}
}

func TestCLILeadingJSONAndTimeBounds(t *testing.T) {
	now := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	norm, err := normalizeLeadingJSON([]string{"--json", "usage", "--group-by", "total", "--from", "9999-12-31T23:59:59Z"})
	if err != nil {
		t.Fatal(err)
	}
	q, err := parse(norm, now)
	if err != nil {
		t.Fatal(err)
	}
	if q.Command != "usage" || q.Group != "" || q.From == nil || q.From.Year() != 9999 {
		t.Fatalf("unexpected parsed request: %+v", q)
	}
	if _, err := json.Marshal(q.From); err != nil {
		t.Fatalf("valid bound failed JSON marshal: %v", err)
	}
	// Value "--help" consumed by --model must not interfere with trailing -h.
	payload := runHelpCase(t, []string{"usage", "--model", "--help", "-h"})
	if payload["command"] != "usage" {
		t.Fatalf("expected usage help when --model consumes --help, got %v", payload["command"])
	}
}

// A date is a day of this machine's clock, as in the desktop.
func TestCLIDatesAreLocalDays(t *testing.T) {
	zone := time.FixedZone("UTC+08:00", 8*3600)
	now := time.Date(2026, 1, 5, 1, 30, 0, 0, zone)
	for raw, want := range map[string]time.Time{
		"today":                time.Date(2026, 1, 5, 0, 0, 0, 0, zone),
		"yesterday":            time.Date(2026, 1, 4, 0, 0, 0, 0, zone),
		"2026-01-02":           time.Date(2026, 1, 2, 0, 0, 0, 0, zone),
		"2026-01-02T00:00:00Z": time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
	} {
		if got, err := parseTimeBound(raw, "usage", now); err != nil || !got.Equal(want) {
			t.Errorf("%s: %v %v", raw, got, err)
		}
	}
	if _, err := parseTimeBound("last week", "usage", now); err == nil {
		t.Error("accepted a phrase")
	}
}

func TestCLIVersionMatchesThePackages(t *testing.T) {
	data, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var build struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &build); err != nil || build.Version != version.Number {
		t.Fatalf("mygo.json holds version %q instead of %q: %v", build.Version, version.Number, err)
	}
	for _, args := range [][]string{{"version"}, {"--version"}, {"version", "--json"}} {
		if doc := runHelpCase(t, args); doc["version"] != version.Number {
			t.Fatal(args, doc)
		}
	}
}

func TestCLIErrorExitCodesAndCancellation(t *testing.T) {
	emptyDir := t.TempDir()
	t.Setenv("TOKENBIT_DATA_DIR", emptyDir)

	var stdout, stderr bytes.Buffer
	rc := runQuery(t.Context(), []string{"status"}, &stdout, &stderr)
	if rc != exitError || !strings.Contains(stdout.String(), `"not_indexed"`) {
		t.Fatalf("not_indexed: rc=%d stdout=%s stderr=%s", rc, stdout.String(), stderr.String())
	}
	if strings.Contains(stderr.String(), emptyDir) || !strings.Contains(stderr.String(), "not initialized") {
		t.Fatalf("not_indexed stderr bad or leaked path: %q", stderr.String())
	}

	// Corrupt path where usage-v3.db is a directory -> index_unavailable without leaking path.
	if err := os.Mkdir(filepath.Join(emptyDir, "usage-v3.db"), 0o700); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	rc = runQuery(t.Context(), []string{"status"}, &stdout, &stderr)
	if rc != exitError || !strings.Contains(stdout.String(), `"index_unavailable"`) {
		t.Fatalf("index_unavailable: rc=%d stdout=%s stderr=%s", rc, stdout.String(), stderr.String())
	}
	if strings.Contains(stderr.String(), emptyDir) {
		t.Fatalf("index_unavailable leaked data dir: %q", stderr.String())
	}

	// Pre-canceled context against a real store returns canceled / exit 130.
	dbDir := t.TempDir()
	t.Setenv("TOKENBIT_DATA_DIR", dbDir)
	db, err := index.Open(dbDir, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	stdout.Reset()
	stderr.Reset()
	rc = runQuery(canceled, []string{"status"}, &stdout, &stderr)
	if rc != exitCanceled || !strings.Contains(stdout.String(), `"canceled"`) {
		t.Fatalf("canceled: rc=%d stdout=%s stderr=%s", rc, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "canceled") {
		t.Fatalf("missing canceled diagnostic: %q", stderr.String())
	}
}
