package cli

import (
	"testing"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

// One adapter that cannot be scanned keeps nobody from seeing the others.
func TestAScanTellsOfEachAdapter(t *testing.T) {
	data := t.TempDir()
	t.Setenv("TOKENBIT_DATA_DIR", data)
	if empty := tell(t, exitOK, "adapter", "scan"); empty["queued"] != false || len(empty.list(t, "scanned")) != 0 {
		t.Fatal("nothing to scan", empty)
	}
	for _, id := range []string{"deaf", "mute", "off"} {
		anAdapter(t, data, id)
	}
	if _, err := adapter.DisableAdapter(data, "off"); err != nil {
		t.Fatal(err)
	}
	doc := tell(t, exitError, "adapter", "scan")
	rows := doc.list(t, "scanned")
	doc.want(t, map[string]any{"ok": false, "queued": true, "scanned.adapter": "deaf", "scanned.error": "unsupported_operation"})
	if len(rows) != 2 {
		t.Fatal("it scans one that is off, or stops at the first", rows)
	}
	tell(t, exitError, "adapter", "scan", "--adapter", "mute").want(t, map[string]any{"scanned.adapter": "mute", "queued": true})
	tell(t, exitError, "adapter", "scan", "--adapter", "nobody").want(t, map[string]any{"error": "unknown_adapter"})
	if files, err := adapter.InboxFiles(data); err != nil || len(files) != 2 {
		t.Fatal("the app is not asked once for each", files, err)
	}
}
