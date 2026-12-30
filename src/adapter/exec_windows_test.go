package adapter

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Windows would run a script beside the program, if the program had no
// extension of its own.
func TestABareProgramIsNotPinned(t *testing.T) {
	from, _ := source(t, acmeManifest())
	bare := strings.TrimSuffix(program(from), ".exe")
	if err := os.Rename(program(from), bare); err != nil {
		t.Fatal(err)
	}
	write(t, bare+".cmd", "exit 0", 0o700)
	if _, err := AddAdapter(t.TempDir(), from, Copied); !errors.Is(err, ErrBinary) {
		t.Fatal("a program without its extension is pinned:", err)
	}
}

func TestACommandRunsTheVeryFile(t *testing.T) {
	t.Setenv("PATHEXT", ".CMD")
	name := filepath.Join(t.TempDir(), "adapter.exe")
	if cmd := isolatedCommand(t.Context(), "", offline, []string{name, "x"}); cmd.Path != name || cmd.Err != nil {
		t.Fatal(cmd.Path, cmd.Err)
	}
}
