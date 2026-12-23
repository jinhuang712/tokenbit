package adapter

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

func agTestUint(b []byte, number, value uint64) []byte {
	b = binary.AppendUvarint(b, number<<3)
	return binary.AppendUvarint(b, value)
}

func agTestBytes(b []byte, number uint64, value []byte) []byte {
	b = binary.AppendUvarint(b, number<<3|2)
	b = binary.AppendUvarint(b, uint64(len(value)))
	return append(b, value...)
}

func TestAntigravityRequestIdentity(t *testing.T) {
	path, db := testDatabase(t)
	execDB(t, db, `
		CREATE TABLE steps (idx INTEGER PRIMARY KEY, metadata BLOB);
		CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB);
	`)
	usage := func(id string, knownCache bool) []byte {
		data := agTestUint(nil, 1, 1535)
		data = agTestUint(data, 2, 11)
		data = agTestUint(data, 3, 8)
		data = agTestUint(data, 6, 24)
		data = agTestUint(data, 9, 3)
		data = agTestUint(data, 10, 5)
		if id != "" {
			data = agTestBytes(data, 11, []byte(id))
		}
		if knownCache {
			data = agTestUint(data, 4, 2)
			data = agTestUint(data, 5, 7)
		}
		return data
	}
	seconds := uint64(1767225600)
	step := func(primary, retry []byte) []byte {
		metadata := agTestBytes(nil, 8, agTestUint(nil, 1, seconds))
		metadata = agTestBytes(metadata, 9, primary)
		if retry != nil {
			metadata = agTestBytes(metadata, 28, agTestBytes(nil, 2, retry))
		}
		return metadata
	}
	gen := func(primary, retry []byte, stepIndices ...uint64) []byte {
		model := agTestUint(nil, 3, 1535)
		model = agTestBytes(model, 4, primary)
		model = agTestBytes(model, 12, agTestUint(agTestUint(nil, 1, 6), 2, 500_000_000))
		model = agTestBytes(model, 19, []byte("gemini-4-neon"))
		if retry != nil {
			model = agTestBytes(model, 17, agTestBytes(nil, 2, retry))
		}
		record := agTestBytes(nil, 1, model)
		if len(stepIndices) != 0 {
			var packed []byte
			for _, index := range stepIndices {
				packed = binary.AppendUvarint(packed, index)
			}
			record = agTestBytes(record, 2, packed)
		}
		return record
	}
	primary := usage("response-a", true)
	retry := usage("response-c", false)
	timedOnly := agTestBytes(nil, 8, agTestUint(nil, 1, seconds+15))
	otherTimed := agTestBytes(nil, 8, agTestUint(nil, 1, seconds+40))
	execDB(t, db, "INSERT INTO steps VALUES (1,?), (2,?), (3,?), (4,?), (5,?), (6,?)",
		step(primary, retry), step(usage("response-b", true), nil), step(usage("", false), nil), []byte{0x80}, timedOnly, otherTimed)
	execDB(t, db, "INSERT INTO gen_metadata VALUES (17,?), (18,?), (19,?), (20,?), (21,?)",
		gen(primary, primary, 1), gen(usage("response-d", false), nil, 3), gen(usage("unplaced", false), nil),
		gen(usage("generation-only", true), usage("generation-retry", true), 5), gen(usage("ambiguous", true), nil, 5, 6))

	batch, err := Database(context.Background(), "antigravity", path)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Events) != 6 || batch.Gaps["antigravity_invalid_metadata"] != 1 ||
		batch.Gaps["antigravity_missing_timestamp"] != 2 || batch.Gaps["antigravity_cache_unknown"] != 2 {
		t.Fatalf("unexpected Antigravity coverage %+v", batch)
	}
	events := make(map[string]meter.Event)
	for _, event := range batch.Events {
		events[event.ID] = event
		if event.Model != "gemini-4-neon" || event.Provider != "google" || event.Connection != "gemini-api" ||
			event.Account != "" {
			t.Fatalf("unexpected Antigravity facts %+v", event)
		}
	}
	id := func(id string) string { return "antigravity:0:" + meter.Hash(id) }
	want := codex.Tokens{Input: 20, Cached: 7, Written: 2, Output: 8, Reasoning: 3, Total: 28}
	if events[id("response-a")].Tokens != want || events[id("response-b")].Tokens != want ||
		events[id("response-c")].Basis != "antigravity_step_retry" || !events[id("response-d")].NoCache {
		t.Fatalf("unexpected request identities %+v", events)
	}
	for _, original := range []string{"response-a", "response-b", "response-c", "response-d"} {
		if !events[id(original)].At.Equal(time.Unix(int64(seconds), 0)) {
			t.Fatalf("step timestamp lost for %s", original)
		}
	}
	// Only the reply that was kept has a recorded time, never its retries.
	for original, ms := range map[string]int64{"response-a": 6500, "response-b": 0, "response-c": 0, "response-d": 6500, "generation-only": 6500, "generation-retry": 0} {
		if got := events[id(original)].OutputMS; got != ms {
			t.Errorf("%s was written in %d ms, want %d", original, got, ms)
		}
	}
	for original, basis := range map[string]string{
		"generation-only":  "antigravity_generation_linked_step",
		"generation-retry": "antigravity_generation_retry_linked_step",
	} {
		event := events[id(original)]
		if event.Basis != basis || !event.At.Equal(time.Unix(int64(seconds+15), 0)) || event.Line != 20 {
			t.Fatalf("generation did not retain linked step time %+v", event)
		}
	}
	cli, err := Database(context.Background(), "antigravity-cli", path)
	if err != nil || len(cli.Events) != len(events) {
		t.Fatalf("unexpected CLI replay %+v %v", cli, err)
	}
	for _, event := range cli.Events {
		if _, ok := events[event.ID]; !ok || event.Client != "antigravity-cli" {
			t.Fatalf("stable response identity or source lost on CLI replay %+v", event)
		}
	}
}
