package adapter

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// inFolder opens the folder of a file, which is made if it is not there.
// Who asks closes it at once: Windows does not rename a folder that is open.
func inFolder(t *testing.T, name string) (*os.Root, string) {
	t.Helper()
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	return root, filepath.Base(name)
}

func write(t *testing.T, name, data string, perm os.FileMode) {
	t.Helper()
	root, base := inFolder(t, name)
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(base, []byte(data), perm); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	root, base := inFolder(t, name)
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// allow sets who may use a file or a folder, whatever the umask is.
func allow(t *testing.T, name string, perm os.FileMode) {
	t.Helper()
	root, base := inFolder(t, name)
	defer func() { _ = root.Close() }()
	if err := root.Chmod(base, perm); err != nil {
		t.Fatal(err)
	}
}

// program is the name of a program on this system.
func program(dir string) string {
	name := filepath.Join(dir, "bin", "adapter")
	if runtime.GOOS == windowsOS {
		name += ".exe"
	}
	return name
}

// source is the folder of an adapter whose program only leaves a trace when it
// is started.
func source(t *testing.T, m Manifest) (dir, trace string) {
	t.Helper()
	dir, trace = t.TempDir(), filepath.Join(t.TempDir(), "started")
	write(t, filepath.Join(dir, ManifestFile), string(encode(t, m)), 0o600)
	write(t, program(dir), "#!/bin/sh\ntouch '"+trace+"'\n", 0o700)
	allow(t, dir, 0o700)
	return dir, trace
}

func TestAddingPinsAndRunsNothing(t *testing.T) {
	data := t.TempDir()
	from, trace := source(t, acmeManifest())
	reg, err := AddAdapter(data, from, Copied)
	if err != nil || reg.Enabled || reg.Linked || reg.Dir != filepath.Join(data, BundlesDir, "acme") || reg.Entrypoint[1] != "--quiet" {
		t.Fatalf("%+v %v", reg, err)
	}
	if reg, err = EnableAdapter(data, "acme"); err != nil || !reg.Enabled || reg.EnabledAt.IsZero() {
		t.Fatal(reg, err)
	}
	if list, err := ReadRegistry(data); err != nil || len(list) != 1 || !list[0].Enabled {
		t.Fatal(list, err)
	}
	if info, err := os.Stat(filepath.Join(data, RegistryFile)); err != nil || runtime.GOOS != windowsOS && info.Mode().Perm() != 0o600 {
		t.Fatal("others can read the registry", err)
	}
	// The copy has a life of its own, and adding again needs a new consent.
	write(t, program(from), "#!/bin/sh\nexit 1\n", 0o700)
	if err := VerifyDigest(reg); err != nil {
		t.Fatal(err)
	}
	again, err := AddAdapter(data, from, Copied)
	if err != nil || again.Enabled || again.BinarySHA256 == reg.BinarySHA256 {
		t.Fatal(again, err)
	}
	if err := VerifyDigest(reg); !errors.Is(err, ErrDigestMismatch) {
		t.Fatal(err)
	}
	if _, err := os.Stat(trace); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("it was started")
	}
}

func TestRemovingLeavesNothingOfTheCopy(t *testing.T) {
	data := t.TempDir()
	from, _ := source(t, acmeManifest())
	if _, err := AddAdapter(data, from, Copied); err != nil {
		t.Fatal(err)
	}
	if reg, err := DisableAdapter(data, "acme"); err != nil || reg.Enabled {
		t.Fatal(err)
	}
	if _, err := RemoveAdapter(data, "acme"); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(filepath.Join(data, BundlesDir)); err != nil || len(left) != 0 {
		t.Fatal("something of it stays", left, err)
	}
	for _, change := range []func(string, string) (RegisteredAdapter, error){EnableAdapter, DisableAdapter, RemoveAdapter, FindAdapter} {
		if _, err := change(data, "acme"); !errors.Is(err, ErrUnknownAdapter) {
			t.Error(err)
		}
	}
}

func TestALinkedFolderStaysWhereItIs(t *testing.T) {
	data := t.TempDir()
	from, _ := source(t, acmeManifest())
	if _, err := AddAdapter(data, from, Copied); err != nil {
		t.Fatal(err)
	}
	reg, err := AddAdapter(data, from, Linked)
	if err != nil || !reg.Linked {
		t.Fatal(reg, err)
	}
	if _, err := os.Stat(filepath.Join(data, BundlesDir, "acme")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the copy before it stays")
	}
	for _, name := range []string{program(from), filepath.Join(from, ManifestFile)} {
		before := read(t, name)
		write(t, name, before+"\n", 0o700)
		if err := VerifyDigest(reg); !errors.Is(err, ErrDigestMismatch) {
			t.Error(filepath.Base(name), "changed:", err)
		}
		if _, err := EnableAdapter(data, "acme"); !errors.Is(err, ErrDigestMismatch) {
			t.Error("a changed adapter is enabled:", err)
		}
		write(t, name, before, 0o700)
	}
	if _, err := RemoveAdapter(data, "acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(program(from)); err != nil {
		t.Fatal("somebody else's folder was deleted:", err)
	}
}

func TestOddFoldersAreRefused(t *testing.T) {
	from, _ := source(t, acmeManifest())
	if _, err := AddAdapter(filepath.Join(from, "data"), from, Copied); !errors.Is(err, ErrBundle) {
		t.Error("the data folder would copy itself:", err)
	}
	if _, err := AddAdapter(t.TempDir(), filepath.Join(from, "none"), Copied); !errors.Is(err, ErrManifest) {
		t.Error(err)
	}
	if err := os.Remove(program(from)); err != nil {
		t.Fatal(err)
	}
	if _, err := AddAdapter(t.TempDir(), from, Copied); !errors.Is(err, ErrBinary) {
		t.Error("nothing to run:", err)
	}
	if runtime.GOOS == windowsOS {
		return // links and the right to run a file are others there
	}
	write(t, program(from), "#!/bin/sh\n", 0o600)
	if _, err := AddAdapter(t.TempDir(), from, Copied); !errors.Is(err, ErrBinary) {
		t.Error("a file that cannot be run:", err)
	}
	if err := errors.Join(os.Remove(program(from)), os.Symlink("/bin/sh", program(from))); err != nil {
		t.Fatal(err)
	}
	if _, err := AddAdapter(t.TempDir(), from, Linked); !errors.Is(err, ErrBinary) {
		t.Error("a link to another program:", err)
	}
	if err := errors.Join(os.RemoveAll(filepath.Join(from, "bin")), os.Symlink("/bin", filepath.Join(from, "bin"))); err != nil {
		t.Fatal(err)
	}
	m := acmeManifest()
	m.Entrypoint = []string{"bin/sh"}
	write(t, filepath.Join(from, ManifestFile), string(encode(t, m)), 0o600)
	if _, err := AddAdapter(t.TempDir(), from, Linked); !errors.Is(err, ErrBinary) {
		t.Error("a folder that is a link:", err)
	}
}

// Another user could swap the program of such a folder after its bytes were
// checked. A copy is safe from that.
func TestALinkedFolderBelongsToItsOwnerAlone(t *testing.T) {
	if runtime.GOOS == windowsOS {
		t.Skip("the mode of a file says nothing there")
	}
	from, _ := source(t, acmeManifest())
	for _, name := range []string{from, filepath.Dir(program(from)), program(from), filepath.Join(from, ManifestFile)} {
		for _, others := range []os.FileMode{0o720, 0o702} {
			allow(t, name, others)
			if _, err := AddAdapter(t.TempDir(), from, Linked); !errors.Is(err, ErrBundle) {
				t.Errorf("%s with %o: %v", filepath.Base(name), others, err)
			}
		}
		if _, err := AddAdapter(t.TempDir(), from, Copied); err != nil {
			t.Error("a copy is refused too:", err)
		}
		allow(t, name, 0o700)
	}
	if _, err := AddAdapter(t.TempDir(), from, Linked); err != nil {
		t.Fatal(err)
	}
}

// Windows tries the extensions of PATHEXT for a name without one. The pinned
// name always has its own.
func TestAProgramOnWindowsIsAnExe(t *testing.T) {
	for entry, want := range map[string]string{
		"bin/adapter": "adapter.exe", "bin/adapter.EXE": "adapter.EXE", "bin/adapter.cmd": "adapter.cmd.exe", "bin/adapter.bat": "adapter.bat.exe",
		"bin/adapter.com": "adapter.com.exe", "bin/adapter.": "adapter..exe",
	} {
		if got := binaryName(windowsOS, "x", entry); got != filepath.Join("x", "bin", want) {
			t.Errorf("%s is %s", entry, got)
		}
	}
	if got := binaryName(darwinOS, "x", "bin/adapter"); got != filepath.Join("x", "bin", "adapter") {
		t.Error(got)
	}
}
