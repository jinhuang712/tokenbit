package index

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/tokenbit/internal/codex"
)

func TestCodexLegacyForkWithSplitParent(t *testing.T) {
	makeTurn := func(turn string, minute, total, last int) string {
		return fmt.Sprintf(`{"type":"event_msg","timestamp":"2026-01-02T12:%02d:00Z","payload":{"type":"task_started","turn_id":%q}}
{"type":"event_msg","timestamp":"2026-01-02T12:%02d:00Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"output_tokens":0,"total_tokens":%d},"last_token_usage":{"input_tokens":%d,"output_tokens":0,"total_tokens":%d}}}}
`, minute, turn, minute+1, total, total, last, last)
	}
	const profile = "synthetic"
	const parentHeader = `{"type":"session_meta","payload":{"id":"parent"}}` + "\n"
	const childHeader = `{"type":"session_meta","payload":{"id":"child","forked_from_id":"parent"}}` + "\n"
	parentA := makeTurn("a", 0, 10, 10)
	parentB := makeTurn("b", 2, 5, 5)
	local := makeTurn("c", 4, 7, 2)
	for _, tc := range []struct {
		name string
		late bool
	}{
		{name: "child discovered before parent segment"},
		{name: "parent segment discovered after restart", late: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database(t)
			ctx := t.Context()
			dir := t.TempDir()
			fixture := func(key, data string) file {
				path := filepath.Join(dir, key+".jsonl")
				writeProfileFixture(t, path, data)
				return file{path: path, key: key, client: "codex", profile: profile}
			}
			a := fixture("parent-a", parentHeader+parentA)
			child := fixture("child", childHeader+parentB+local)
			newScanner := func() scanner {
				states, err := db.load(ctx)
				if err != nil {
					t.Fatal(err)
				}
				return scanner{store: db, states: states, failed: map[string]map[string]string{profile: {}}, notify: func() {}}
			}
			scan := newScanner()
			if tc.late {
				if err := scan.update(ctx, []file{a, child}, true); err != nil {
					t.Fatal(err)
				}
				if usage := read(t, db, Filter{Session: scan.states[child.key].Cursor.Session}); usage.Totals.Total != 7 {
					t.Fatalf("child usage without parent segment: %d, want 7", usage.Totals.Total)
				}
				scan = newScanner()
			}
			b := fixture("parent-b", parentHeader+parentB)
			if err := scan.update(ctx, []file{a, child, b}, true); err != nil {
				t.Fatal(err)
			}
			all := read(t, db, Filter{})
			childUsage := read(t, db, Filter{Session: scan.states[child.key].Cursor.Session})
			if all.Totals.Total != 17 || childUsage.Totals.Total != 2 {
				t.Fatalf("total usage %d, child usage %d, want 17 and 2", all.Totals.Total, childUsage.Totals.Total)
			}
			if err := scan.update(ctx, []file{child}, false); err != nil {
				t.Fatal(err)
			}
			if again := read(t, db, Filter{}); again.Revision != all.Revision {
				t.Fatalf("unchanged fork committed a new revision: got %d, want %d", again.Revision, all.Revision)
			}
			ch, err := readChange(ctx, child, scan.states[child.key], func(string) map[string]bool {
				return map[string]bool{codex.Hash("a"): true, codex.Hash("b"): true, codex.Hash("unrelated"): true}
			})
			if err != nil || ch != nil {
				t.Fatalf("unrelated parent turn caused a replay: change %t, error %v", ch != nil, err)
			}
		})
	}
}
