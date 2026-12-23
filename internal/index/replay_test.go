package index

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestCodexResponseReplayPreservesChargeContext(t *testing.T) {
	db := database(t)
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	writeProfileFixture(t, path, `{"type":"session_meta","payload":{"id":"s","model_provider":"openai"}}`+"\n"+
		`{"type":"turn_context","payload":{"turn_id":"before","cwd":"/original","model":"gpt-5.5"}}`+"\n"+
		`{"type":"token_usage_record","timestamp":"2026-01-06T14:00:00Z","payload":{"response_id":"r","usage":{"input_tokens":5,"output_tokens":0,"total_tokens":5}}}`+"\n")
	source := file{path: path, key: "file", client: "codex", profile: "synthetic"}
	ctx := t.Context()
	before, err := readChange(ctx, source, stream{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	boundary := instant.Add(time.Hour)
	prefs := meter.Preferences{
		Bindings: []meter.Binding{
			{Profile: source.profile, Client: source.client, Connection: "openai", From: instant, Until: boundary, Target: "original", Subscription: "chatgpt", Kind: "included"},
			{Profile: source.profile, Client: source.client, Connection: "openai", From: boundary, Target: "later", Subscription: "chatgpt", Kind: "extra"},
		},
		Prices: []meter.Price{
			{Model: "gpt-5.5", From: instant, Until: boundary, Input: 10000, Read: 1000},
			{Model: "gpt-5.5", From: boundary, Until: boundary.Add(2 * time.Hour), Input: 20000, Read: 2000},
		},
	}
	if err := db.commit(ctx, []change{*before}, Status{}, prefs, true); err != nil {
		t.Fatal(err)
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := f.WriteString(`{"type":"turn_context","payload":{"turn_id":"after","cwd":"/replay","model":"gpt-5.4"}}` + "\n" +
		`{"type":"token_usage_record","timestamp":"2026-01-06T16:00:00Z","payload":{"response_id":"r","usage":{"input_tokens":5,"cached_input_tokens":2,"output_tokens":0,"total_tokens":5}}}` + "\n")
	if err := f.Close(); writeErr != nil || err != nil {
		t.Fatalf("append replay: write %v, close %v", writeErr, err)
	}
	after, err := readChange(ctx, source, before.state, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after.replace {
		t.Fatal("expected to resume from the saved cursor")
	}
	if err := db.commit(ctx, []change{*after}, Status{}, prefs, false); err != nil {
		t.Fatal(err)
	}

	got := read(t, db, Filter{Session: before.state.Cursor.Session})
	if len(got.Events) != 1 || got.Totals.Total != 5 {
		t.Fatalf("expected one charge for five tokens: %+v", got.Events)
	}
	e := got.Events[0]
	if e.Account != "original" || e.Kind != "included" || !e.At.Equal(instant) || e.Model != "gpt-5.5" || e.Project != meter.Hash(filepath.Clean("/original")) {
		t.Fatalf("replay changed the original charge's context: %+v", e)
	}
	if e.NoCache || e.Cached != 2 || e.Estimate == nil || *e.Estimate != 32000.0/1e9 {
		t.Fatalf("expected the richer cache measurement priced at the original rates: %+v", e)
	}
}

func TestUpgradeRechecksCodexReplayOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	writeProfileFixture(t, path, `{"type":"session_meta","payload":{"id":"s","model_provider":"openai"}}
{"type":"token_usage_record","timestamp":"2026-01-06T14:00:00Z","payload":{"response_id":"r","usage":{"input_tokens":5,"output_tokens":0,"total_tokens":5}}}
`)
	f := file{path: path, key: "file", client: "codex", profile: "synthetic"}
	before, err := readChange(t.Context(), f, stream{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	old := before.state
	old.CodexReplayChecked = false
	rebuilt, err := readChange(t.Context(), f, old, nil)
	if err != nil || rebuilt == nil || !rebuilt.replace || len(rebuilt.events) != 1 || !rebuilt.state.CodexReplayChecked {
		t.Fatalf("rebuild: %+v %v", rebuilt, err)
	}
	if next, err := readChange(t.Context(), f, rebuilt.state, nil); err != nil || next != nil {
		t.Fatalf("repeated upgrade: %+v %v", next, err)
	}
}
