package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestPlanCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TOKENBIT_DATA_DIR", dir)
	run := func(line string) (string, int) {
		t.Helper()
		var out bytes.Buffer
		code := runQuery(t.Context(), strings.Fields(line), &out, io.Discard)
		if !json.Valid(out.Bytes()) {
			t.Fatal(line, out.String())
		}
		return strings.TrimSpace(out.String()), code
	}
	for _, step := range []struct{ line, want string }{
		{"plan", `{"plans":{},"schema_version":3}`},
		{"plan set --subscription opencode-go --plan go", `{"after":{"opencode-go":"go"},"before":{},"schema_version":3}`},
		{"plan list --json", `{"plans":{"opencode-go":"go"},"schema_version":3}`},
		{"plan set --plan go-plus --subscription opencode-go", `{"after":{"opencode-go":"go-plus"},"before":{"opencode-go":"go"},"schema_version":3}`},
	} {
		if got, code := run(step.line); got != step.want || code != exitOK {
			t.Errorf("%s: %s", step.line, got)
		}
	}
	for _, line := range []string{
		"plan drop", "plan set", "plan remove", "plan set --subscription claude --plan go", "plan set --subscription opencode-go --plan max",
		"plan set --subscription opencode-go", "plan list --plan go",
	} {
		if got, code := run(line); code == exitOK || !strings.Contains(got, "invalid_arguments") {
			t.Errorf("%s: %s", line, got)
		}
	}
	if p, err := meter.ReadPreferences(dir); err != nil || p.Plans["opencode-go"] != "go-plus" {
		t.Fatal("a refused command changed the plan", p.Plans, err)
	}
	if got, code := run("plan remove --subscription opencode-go"); code != exitOK || !strings.Contains(got, `"after":{}`) {
		t.Error(got)
	}
	if _, err := meter.DecodePreferences([]byte(`{"plans":{"opencode-go":"max"}}`)); err == nil {
		t.Error("accepted an unknown plan")
	}
}
