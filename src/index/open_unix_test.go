//go:build !windows

package index

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestOpenRegularNoBlockRejectsFIFOsAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := unix.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfigFile(fifo); err == nil {
		t.Fatal("readConfigFile accepted leaf FIFO")
	}
	if _, err := readConfigFile(filepath.Join(fifo, "opencode.json")); err == nil {
		t.Fatal("readConfigFile accepted FIFO parent directory")
	}
	regular := filepath.Join(dir, "real.toml")
	if err := os.WriteFile(regular, []byte("model = \"gpt-5\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.toml")
	if err := os.Symlink(regular, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfigFile(link); err == nil {
		t.Fatal("readConfigFile followed symlink")
	}
	if data, err := readConfigFile(regular); err != nil || string(data) != "model = \"gpt-5\"\n" {
		t.Fatalf("readConfigFile failed on regular file: %q %v", data, err)
	}
}
