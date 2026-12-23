package meter

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNoticesSplitTheOldSwitch(t *testing.T) {
	dir := t.TempDir()
	read := func() Notices {
		t.Helper()
		p, err := ReadPreferences(dir)
		if err != nil {
			t.Fatal(err)
		}
		return p.Notices()
	}
	if got := read(); got != (Notices{RunOut: true, Credits: true}) {
		t.Fatal(got)
	}
	// A file from before the split: turning one off leaves the other as it was.
	if err := SaveNotices(dir, func(n *Notices) { n.RunOut = false }); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != (Notices{Credits: true}) {
		t.Fatal(got)
	}
	if err := SaveNotices(dir, func(n *Notices) { n.RunOut, n.Credits = true, false }); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != (Notices{RunOut: true}) {
		t.Fatal(got)
	}
	old := []byte(`{"disabled":[],"notifications":false,"bindings":[],"payments":[],"prices":[],"windows":[]}`)
	if err := os.WriteFile(filepath.Join(dir, PreferencesFile), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != (Notices{}) {
		t.Fatal(got)
	}
}
