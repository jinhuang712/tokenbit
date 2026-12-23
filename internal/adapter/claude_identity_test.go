package adapter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func claudeIdentityRow(id, usage string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-12-19T12:00:00Z","sessionId":"session","userType":"external","billing_account_id":"private-unrelated","message":{"id":%q,"model":"claude-opus-5","usage":{%s}}}`+"\n", id, usage)
}

func TestClaudeBillingIdentityIsPerRequest(t *testing.T) {
	const tokens = `"input_tokens":4,"output_tokens":1`
	input := claudeIdentityRow("first", tokens+`,"billing_account_id":"private-first"`) +
		claudeIdentityRow("second", tokens+`,"billing_account_id":"private-second"`) +
		claudeIdentityRow("missing", tokens) +
		claudeIdentityRow("nonstring", tokens+`,"billing_account_id":["private-invalid"]`)
	batch, err := Claude(t.Context(), strings.NewReader(input), 0, 0)
	if err != nil || len(batch.Events) != 4 {
		t.Fatalf("billing identity batch: %+v (%v)", batch, err)
	}
	for i, want := range []string{meter.Hash("private-first"), meter.Hash("private-second"), "", ""} {
		event := batch.Events[i]
		if event.Account != want || event.AccountConflict || event.NoUsage {
			t.Fatalf("request %d: %+v, expected account %q", i, event, want)
		}
	}
	state, err := json.Marshal(batch)
	if err != nil || strings.Contains(string(state), "private-") {
		t.Fatalf("account metadata escaped sanitization: %s (%v)", state, err)
	}
}

func TestClaudeBillingEvidenceSurvivesSplitRowsAndReportsConflict(t *testing.T) {
	const tokens = `"input_tokens":4,"output_tokens":1`
	const first = `"billing_account_id":"private-first"`
	const other = `"billing_account_id":"private-other"`
	read := func(input string, offset, line int64) meter.Batch {
		t.Helper()
		batch, err := Claude(t.Context(), strings.NewReader(input), offset, line)
		if err != nil || len(batch.Events) != 1 {
			t.Fatalf("billing identity batch: %+v (%v)", batch, err)
		}
		return batch
	}
	split := read(claudeIdentityRow("same", first)+claudeIdentityRow("same", tokens), 0, 0)
	event := split.Events[0]
	if event.NoUsage || event.AccountConflict || event.Account != meter.Hash("private-first") {
		t.Fatalf("incomplete row lost its evidence: %+v", event)
	}

	conflict := read(claudeIdentityRow("same", other), split.Offset, split.Line)
	MergeClaude(&event, conflict.Events[0])
	if event.NoUsage || !event.AccountConflict || event.Account != "" {
		t.Fatalf("conflicting account was retained: %+v", event)
	}
	same := read(claudeIdentityRow("same", tokens+","+first), conflict.Offset, conflict.Line)
	MergeClaude(&event, same.Events[0])
	if !event.AccountConflict || event.Account != "" {
		t.Fatalf("later evidence cleared a conflict: %+v", event)
	}

	known := same.Events[0]
	MergeClaude(&known, event)
	if !known.AccountConflict || known.Account != "" {
		t.Fatalf("merged evidence dropped a conflict: %+v", known)
	}
}
