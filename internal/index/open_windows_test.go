//go:build windows

package index

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenRegularNoBlockReadsRegularFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("ok\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f, info, err := openRegularNoBlock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if !info.Mode().IsRegular() || info.Size() != 3 {
		t.Fatalf("unexpected file info: mode=%v size=%d", info.Mode(), info.Size())
	}
}
