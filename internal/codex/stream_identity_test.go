package codex

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestBillingIdentityUsesOnlyRequestEvidence(t *testing.T) {
	header := `{"type":"session_meta","payload":{"id":"session","creator_account_id":"private-creator","billing_account_id":"private-header","account_scoped":true}}` + "\n"
	request := func(id, metadata string) string {
		return fmt.Sprintf(`{"type":"token_usage_record","timestamp":"2026-01-02T12:01:00Z","payload":{"response_id":%q,%s"usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}`+"\n", id, metadata)
	}
	cursor := Cursor{}
	first, err := cursor.Read(t.Context(), strings.NewReader(header+
		request("first", `"billing_account_id":"private-first",`)), nil)
	if err != nil || len(first) != 1 || first[0].BillingAccount != Hash("private-first") ||
		cursor.Account != Hash("private-creator") {
		t.Fatalf("first request: %+v, creator %q, error %v", first, cursor.Account, err)
	}
	next, err := cursor.Read(t.Context(), strings.NewReader(
		request("second", `"billing_account_id":"private-second",`)+
			request("missing", `"creator_account_id":"private-nonbilling",`)+
			request("nonstring", `"billing_account_id":{"id":"private-invalid"},`)), nil)
	if err != nil || len(next) != 3 || next[0].BillingAccount != Hash("private-second") ||
		next[1].BillingAccount != "" || next[2].BillingAccount != "" ||
		cursor.Account != Hash("private-creator") {
		t.Fatalf("resumed requests: %+v, creator %q, error %v", next, cursor.Account, err)
	}
	state, err := json.Marshal([]any{cursor, first, next})
	if err != nil || strings.Contains(string(state), "private-") {
		t.Fatalf("account metadata escaped sanitization: %s (%v)", state, err)
	}
}

func TestBillingIdentityDoesNotApplyToCounterDelta(t *testing.T) {
	input := `{"type":"session_meta","payload":{"id":"session","creator_account_id":"creator"}}` + "\n" +
		`{"type":"event_msg","timestamp":"2026-01-02T12:01:00Z","payload":{"type":"token_count","billing_account_id":"unexpected","info":{"total_token_usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5},"last_token_usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}}` + "\n"
	cursor := Cursor{}
	events, err := cursor.Read(t.Context(), strings.NewReader(input), nil)
	if err != nil || len(events) != 1 || events[0].BillingAccount != "" || cursor.Account != Hash("creator") {
		t.Fatalf("counter delta: %+v, creator %q, error %v", events, cursor.Account, err)
	}
}
