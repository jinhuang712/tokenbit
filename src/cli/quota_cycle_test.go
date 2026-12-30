package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// cycleFolder is an index with readings of three quotas: one with a running and
// a completed week, one whose reset has passed, and one that nobody knows.
func cycleFolder(t *testing.T, now time.Time) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TOKENBIT_DATA_DIR", dir)
	used := 30.
	reading := func(account string, ago, left time.Duration) meter.Sample {
		at := now.Add(-ago)
		return meter.Sample{Client: "codex", Subscription: "chatgpt", Account: account, Pool: "codex", Minutes: 7 * 24 * 60, AsOf: at, Reset: at.Add(left), Used: &used, Fixed: true}
	}
	const day = 24 * time.Hour
	data, err := json.Marshal(meter.Preferences{Windows: []meter.Sample{
		reading("runs", time.Hour, 2*day), reading("runs", 6*day, time.Hour), reading("over", 3*day, day),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, meter.PreferencesFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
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
}

func reply(t *testing.T, line string, want int) map[string]any {
	t.Helper()
	var out, diag bytes.Buffer
	if code := runQuery(t.Context(), strings.Fields(line), &out, &diag); code != want {
		t.Fatalf("%s: %d %s", line, code, out.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestQuotaCycleCommands(t *testing.T) {
	cycleFolder(t, time.Now().UTC())
	groups := map[string]string{}
	windows, _ := reply(t, "windows", exitOK)["windows"].([]any)
	for _, one := range windows {
		w, _ := one.(map[string]any)
		groups[w["account"].(string)], _ = w["quota_cycle_group"].(string)
	}
	if len(groups) != 2 || groups["runs"] == "" || groups["over"] == "" {
		t.Fatal(groups)
	}
	for _, command := range []string{"usage", "models"} {
		for flags, back := range map[string]float64{"": 0, " --previous=false": 0, " --previous": 1} {
			doc := reply(t, command+" --quota-cycle "+groups["runs"]+flags, exitOK)
			cycle, _ := doc["quota_cycle"].(map[string]any)
			filter, _ := doc["filter"].(map[string]any)
			if cycle["available"] != true || cycle["back"] != back || cycle["has_previous"] != true || cycle["account"] != "runs" || cycle["starts_at"] != filter["from"] || filter["subscription"] != "chatgpt" {
				t.Errorf("%s%s: %v within %v", command, flags, cycle, filter)
			}
			if doc["metric_state"] != "no_observations" {
				t.Error(command, flags, doc["metric_state"])
			}
		}
		if doc := reply(t, command+" --quota-cycle "+groups["over"]+" --previous", exitOK); doc["quota_cycle"] == nil {
			t.Error(doc)
		}
		for line, want := range map[string][2]string{
			groups["over"]:   {"reset_passed", "--previous has"},
			"private-secret": {"unknown_group", "tokenbit windows"},
		} {
			doc := reply(t, command+" --quota-cycle "+line, exitError)
			message, _ := doc["message"].(string)
			if doc["error"] != errCycle || doc["reason"] != want[0] || !strings.Contains(message, want[1]) || strings.Contains(message, "private") {
				t.Errorf("%s: %v", command, doc)
			}
		}
	}
}

func TestQuotaCycleStandsAlone(t *testing.T) {
	for line, want := range map[string]string{
		"usage --previous":                                "--previous needs --quota-cycle",
		"models --quota-cycle=":                           "--quota-cycle needs a quota_cycle_group",
		"models --quota-cycle":                            "--quota-cycle needs a value",
		"usage --quota-cycle g --previous=maybe":          "--previous does not take this value",
		"usage --quota-cycle g --account a":               "cannot combine",
		"usage --quota-cycle g --subscription claude":     "cannot combine",
		"usage --quota-cycle g --include-inferred=false":  "cannot combine",
		"models --quota-cycle g --from 2026-01-01":        "cannot combine",
		"models --quota-cycle g --until today --previous": "cannot combine",
		"activity --quota-cycle g":                        "unknown flag",
		"economics --quota-cycle g":                       "unknown flag",
		"report --previous":                               "unknown flag",
	} {
		message, _ := reply(t, line, exitInvalidArg)["message"].(string)
		if !strings.Contains(message, want) {
			t.Errorf("%s: %q, want %q", line, message, want)
		}
	}
	q, err := parse(strings.Fields("usage --quota-cycle g --previous --client codex --model m --group-by day --limit 3"), time.Now())
	if err != nil || q.CycleGroup != "g" || q.CycleBack != 1 || q.Client != "codex" || q.Model != "m" || q.Group != "day" || q.Limit != 3 {
		t.Error(q, err)
	}
}
