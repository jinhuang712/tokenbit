package adapter

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestACopyHoldsPlainFilesAlone(t *testing.T) {
	from, _ := source(t, acmeManifest())
	write(t, filepath.Join(from, ".git", "config"), "x", 0o600)
	write(t, filepath.Join(from, "docs", "deep", "a.txt"), "text", 0o644)
	reg, err := AddAdapter(t.TempDir(), from, Copied)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(reg.Dir, "docs", "deep", "a.txt")); got != "text" {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(reg.Dir, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the history came along")
	}
	if runtime.GOOS == windowsOS {
		return // the rights and the links are others there
	}
	for name, want := range map[string]os.FileMode{"docs": 0o700, "docs/deep/a.txt": 0o600, "bin/adapter": 0o700} {
		if info, err := os.Stat(filepath.Join(reg.Dir, name)); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v", name, info.Mode(), err)
		}
	}
	for what, to := range map[string]string{"a file outside": "/etc/hosts", "a folder outside": "/etc", "a file beside it": "a.txt"} {
		link := filepath.Join(from, "docs", "deep", "link")
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
		if _, err := AddAdapter(t.TempDir(), from, Copied); !errors.Is(err, ErrBundle) {
			t.Errorf("a link to %s is copied: %v", what, err)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
}

// What was there before comes back when the new copy cannot stay.
func TestAnUndoneCopyBringsTheOldOneBack(t *testing.T) {
	home := t.TempDir()
	b := &bundle{home: home, id: "acme"}
	for _, text := range []string{"old", "new"} {
		from := t.TempDir()
		write(t, filepath.Join(from, "a.txt"), text, 0o600)
		b.old, b.placed = "", false
		if _, err := b.install(from); err != nil {
			t.Fatal(err)
		}
	}
	b.undo()
	if got := read(t, filepath.Join(home, "acme", "a.txt")); got != "old" {
		t.Fatal(got)
	}
	if left, err := os.ReadDir(home); err != nil || len(left) != 1 {
		t.Fatal("something else stays:", left, err)
	}
}
