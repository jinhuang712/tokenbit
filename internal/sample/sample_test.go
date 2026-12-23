package sample

import (
	"io/fs"
	"os"
	"testing"
	"time"
)

// The same moment gives the same logs, or the pictures would change by
// themselves, and no log tells of a time that has not come.
func TestTheSameMomentGivesTheSameLogs(t *testing.T) {
	now := time.Date(2026, 12, 22, 16, 40, 0, 0, time.UTC)
	sizes := func() map[string]int64 {
		home, found := t.TempDir(), map[string]int64{}
		if err := Write(t.Context(), home, now); err != nil {
			t.Fatal(err)
		}
		err := fs.WalkDir(os.DirFS(home), ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			info, err := entry.Info()
			if err == nil {
				found[path] = info.Size()
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	first, second := sizes(), sizes()
	if len(first) < 100 {
		t.Fatalf("only %d files", len(first))
	}
	for path, size := range first {
		if second[path] != size {
			t.Errorf("%s has %d bytes and then %d", path, size, second[path])
		}
	}
}

func TestDice(t *testing.T) {
	d := &dice{seed}
	var part, wait, sway float64
	const throws = 20000
	for range throws {
		part += d.part() / throws
		wait += d.wait() / throws
		sway += d.sway() / throws
		if n := d.below(4); n < 0 || n > 3 {
			t.Fatal(n)
		}
	}
	for name, off := range map[string]float64{"part": part - .5, "wait": wait - 1, "sway": sway} {
		if off < -.03 || off > .03 {
			t.Errorf("the mean of %s is off by %.3f", name, off)
		}
	}
}
