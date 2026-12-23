package index

import (
	"errors"
	"os"
	"testing"

	"github.com/jinhuang712/tokenbit/internal/codex"
)

func TestClassifyReadError(t *testing.T) {
	if got := classifyReadError(file{}, os.ErrPermission); got != "permission_denied" {
		t.Fatalf("got %q, want permission_denied", got)
	}
	if got := classifyReadError(file{}, codex.ErrParent); got != "unresolved_fork" {
		t.Fatalf("got %q, want unresolved_fork", got)
	}
	if got := classifyReadError(file{db: true}, errors.New("locked")); got != "database_snapshot_unavailable" {
		t.Fatalf("got %q, want database_snapshot_unavailable", got)
	}
	if got := classifyReadError(file{}, errors.New("boom")); got != "read_failed" {
		t.Fatalf("got %q, want read_failed", got)
	}
}
