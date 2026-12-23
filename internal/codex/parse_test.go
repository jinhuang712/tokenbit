package codex

import (
	"errors"
	"strings"
	"testing"
)

func TestDirectModeKeepsBaselineAcrossNilTotal(t *testing.T) {
	header := `{"type":"session_meta","payload":{"id":"s1"}}` + "\n"
	req := `{"timestamp":"2026-01-02T12:00:00Z","type":"token_usage_record","payload":{"response_id":"r1","usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}` + "\n"
	snap := `{"timestamp":"2026-01-02T12:00:01Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5},"last_token_usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}}` + "\n"
	emptyInfo := `{"timestamp":"2026-01-02T12:00:02Z","type":"event_msg","payload":{"type":"token_count","info":{"model_context_window":200000}}}` + "\n"
	snapRepeat := `{"timestamp":"2026-01-02T12:00:03Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}}` + "\n"
	unpairedSnap := `{"timestamp":"2026-01-02T12:00:04Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":8,"output_tokens":2,"total_tokens":10}}}}` + "\n"

	var c Cursor
	events, err := c.Read(t.Context(), strings.NewReader(header+req+snap+emptyInfo+snapRepeat+unpairedSnap), nil)
	if err != nil || len(events) != 1 {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	if c.Reasons["missing_request"] != 1 {
		t.Fatalf("expected exactly 1 missing_request gap, got %+v", c.Reasons)
	}
}

func TestOversizeLineAndErrorGuards(t *testing.T) {
	header := `{"type":"session_meta","payload":{"id":"s1"}}` + "\n"
	oversize := strings.Repeat("x", codexMaxLine+64) + "\n"
	malformed := `{"type":"token_count",` + "\n"
	otherThread := `{"timestamp":"2026-01-02T12:00:00Z","type":"token_usage_record","payload":{"thread_id":"other","response_id":"r1","usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}` + "\n"
	okReq := `{"timestamp":"2026-01-02T12:00:01Z","type":"token_usage_record","payload":{"response_id":"r2","usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}` + "\n"

	var c Cursor
	events, err := c.Read(t.Context(), strings.NewReader(header+oversize+malformed+otherThread+okReq), nil)
	if err != nil || len(events) != 1 || c.Reasons["oversize_line"] != 1 || c.Reasons["malformed_record"] != 1 || c.Reasons["other_thread"] != 1 {
		t.Fatalf("unexpected parse state: events=%d reasons=%+v err=%v", len(events), c.Reasons, err)
	}
	var partial Cursor
	if _, err := partial.Read(t.Context(), strings.NewReader(header+strings.Repeat("x", codexMaxLine+64)), nil); err != nil || !partial.Partial || partial.Reasons["oversize_line"] != 0 {
		t.Fatalf("partial oversize line: cursor=%+v err=%v", partial, err)
	}
	var dup Cursor
	if _, err := dup.Read(t.Context(), strings.NewReader(header+header), nil); err == nil {
		t.Fatal("accepted duplicate session_meta")
	}
	var missing Cursor
	if _, err := missing.Read(t.Context(), strings.NewReader(`{"type":"session_meta","payload":{}}`+"\n"), nil); err == nil {
		t.Fatal("accepted missing session id")
	}
}

func TestDeferredForkAndPrefixCheck(t *testing.T) {
	input := `{"type":"session_meta","payload":{"id":"child","forked_from_id":"parent"}}` + "\n"
	var c Cursor
	_, err := c.Read(t.Context(), strings.NewReader(input), nil)
	var deferred *DeferredFork
	if !errors.As(err, &deferred) || !errors.Is(err, ErrParent) || deferred.Error() != ErrParent.Error() {
		t.Fatalf("expected DeferredFork wrapping ErrParent, got %v", err)
	}
	c.Started = []string{"t1", "t2", "t3"}
	c.FirstLocalTurn = 3
	if !c.ForkPrefixMatches(map[string]bool{"t1": true, "t2": true}) {
		t.Fatal("matching prefix rejected")
	}
	if c.ForkPrefixMatches(map[string]bool{"t1": true, "t2": true, "t3": true}) {
		t.Fatal("local turn present in parent accepted")
	}
	if c.ForkPrefixMatches(map[string]bool{"t1": true}) {
		t.Fatal("missing inherited turn accepted")
	}
}

func TestDirectModeNilTotalBeforeSnapshotKeepsAwaitingState(t *testing.T) {
	header := `{"type":"session_meta","payload":{"id":"s1"}}` + "\n"
	req := `{"timestamp":"2026-01-02T12:00:00Z","type":"token_usage_record","payload":{"response_id":"r1","usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}` + "\n"
	ctxOnly := `{"timestamp":"2026-01-02T12:00:01Z","type":"event_msg","payload":{"type":"token_count","info":{"model_context_window":200000}}}` + "\n"
	snap := `{"timestamp":"2026-01-02T12:00:02Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}}` + "\n"
	var c Cursor
	events, err := c.Read(t.Context(), strings.NewReader(header+req+ctxOnly+snap), nil)
	if err != nil || len(events) != 1 || c.Reasons["missing_request"] != 0 {
		t.Fatalf("expected no false missing_request gap, events=%d reasons=%+v err=%v", len(events), c.Reasons, err)
	}
}

func TestForkBoundaryMaxInt64DoesNotWrapNegative(t *testing.T) {
	header := `{"type":"session_meta","payload":{"id":"child","forked_from_id":"parent","subagent_history_start_ordinal":9223372036854775807}}` + "\n"
	var c Cursor
	_, err := c.Read(t.Context(), strings.NewReader(header), nil)
	if !errors.Is(err, ErrParent) || c.InheritedThrough != 0 {
		t.Fatalf("max int64 boundary should fall back to parent verification without wrap: InheritedThrough=%d err=%v", c.InheritedThrough, err)
	}
}
