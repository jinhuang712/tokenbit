package adapter

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

// The registry lists the adapters that the owner added, each pinned to the
// bytes that it had then. Nothing else ever runs: neither PATH nor any other
// folder is searched for one.

const (
	// RegistryFile is the list of adapters in the data folder.
	RegistryFile = "adapters.json"
	// BundlesDir holds the copies of the adapters in the data folder.
	BundlesDir = "adapters"

	registryLock    = "adapters.lock"
	registrySchema  = 1
	maxRegistrySize = 16 << 20
	maxAdapters     = 64
	maxBinarySize   = 512 << 20
	nonceBytes      = 8
	privateFile     = 0o600
	privateDir      = 0o700
	othersWrite     = 0o022
)

// The reasons for which an adapter cannot be added, changed or run.
var (
	ErrRegistry       = errors.New("invalid_adapter_registry") // all of it, or the entry of one adapter
	ErrRegistryBusy   = errors.New("adapter_registry_busy")
	ErrRegistryWrite  = errors.New("adapter_registry_write_failed")
	ErrUnknownAdapter = errors.New("unknown_adapter")
	ErrBinary         = errors.New("adapter_binary_unavailable")
	ErrDigestMismatch = errors.New("digest_mismatch")
)

// RegisteredAdapter is an adapter as the owner approved it. What it may do is
// kept here and not read from its folder again.
type RegisteredAdapter struct {
	ID             string        `json:"id"`
	Version        string        `json:"version"`
	Dir            string        `json:"dir"`
	Linked         bool          `json:"linked,omitempty"` // the folder belongs to somebody else
	Entrypoint     []string      `json:"entrypoint"`       // the absolute path, then the arguments
	BinarySHA256   string        `json:"binary_sha256"`
	ManifestSHA256 string        `json:"manifest_sha256"`
	Enabled        bool          `json:"enabled"`
	Capabilities   []string      `json:"capabilities"`
	ReadScopes     []ReadScope   `json:"read_scopes,omitempty"`
	EnvAllow       []string      `json:"env_allow,omitempty"`
	Network        NetworkPolicy `json:"network,omitzero"`
	AddedAt        time.Time     `json:"added_at"`
	EnabledAt      time.Time     `json:"enabled_at,omitzero"`
	Manifest       Manifest      `json:"manifest"`
}

var sha256Hex = regexp.MustCompile("^[0-9a-f]{64}$")

// valid checks an entry against its own manifest, so that no edit by hand can
// widen what was approved.
func (r RegisteredAdapter) valid() bool {
	return r.Manifest.Validate() == nil && r.pinned() && r.approved(r.Manifest)
}

func (r RegisteredAdapter) pinned() bool {
	return filepath.IsAbs(r.Dir) && sha256Hex.MatchString(r.BinarySHA256) && sha256Hex.MatchString(r.ManifestSHA256) &&
		len(r.Entrypoint) == len(r.Manifest.Entrypoint) && r.Entrypoint[0] == binaryName(runtime.GOOS, r.Dir, r.Manifest.Entrypoint[0])
}

func (r RegisteredAdapter) approved(m Manifest) bool {
	return r.ID == m.ID && r.Version == m.Version && slices.Equal(r.Entrypoint[1:], m.Entrypoint[1:]) &&
		slices.Equal(r.Capabilities, m.Capabilities) && slices.Equal(r.ReadScopes, m.ReadScopes) &&
		slices.Equal(r.EnvAllow, m.EnvAllow) && reflect.DeepEqual(r.Network, m.Network)
}

// binaryName is the one path that an entrypoint has. On Windows that is always
// an .exe, which the manifest need not say, so that one manifest serves every
// system. Without the extension Windows would look for others (PATHEXT), and
// could start an adapter.cmd beside the file whose bytes are pinned.
func binaryName(system, dir, entry string) string {
	name := filepath.Join(dir, filepath.FromSlash(entry))
	if system == windowsOS && !strings.EqualFold(filepath.Ext(name), ".exe") {
		return name + ".exe"
	}
	return name
}

// findBinary finds the program of an adapter in its folder. A link could lead
// out of the folder, or somewhere else tomorrow.
func findBinary(dir, entry string) (string, error) {
	name := binaryName(runtime.GOOS, dir, entry)
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != windowsOS && info.Mode().Perm()&0o111 == 0 {
		return "", ErrBinary
	}
	root, rootErr := filepath.EvalSymlinks(dir)
	resolved, nameErr := filepath.EvalSymlinks(name)
	rel, relErr := filepath.Rel(dir, name)
	if errors.Join(rootErr, nameErr, relErr) != nil || resolved != filepath.Join(root, rel) {
		return "", ErrBinary
	}
	return name, nil
}

// Placement says where the files of an adapter stay.
type Placement int

// Where the files of an adapter can stay.
const (
	Copied Placement = iota // in the data folder, as they are now
	Linked                  // where they are, if nobody but their owner can write there
)

// pin reads the adapter in a folder and writes down what it is now.
func pin(dir string, at Placement) (RegisteredAdapter, error) {
	m, data, err := ReadManifest(dir)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	name, err := findBinary(dir, m.Entrypoint[0])
	if err != nil {
		return RegisteredAdapter{}, err
	}
	sum, err := readProgram(dir, name, io.Discard)
	if err != nil || sum == "" {
		return RegisteredAdapter{}, ErrBinary
	}
	return RegisteredAdapter{
		ID: m.ID, Version: m.Version, Dir: dir, Linked: at == Linked, Entrypoint: append([]string{name}, m.Entrypoint[1:]...),
		BinarySHA256: sum, ManifestSHA256: digestOf(data), Capabilities: m.Capabilities, ReadScopes: m.ReadScopes,
		EnvAllow: m.EnvAllow, Network: m.Network, AddedAt: time.Now().UTC(), Manifest: m,
	}, nil
}

// AddAdapter registers the adapter in a folder without starting it: a copy of
// it, or the folder where it is. An adapter with the same ID gives way to it,
// and the owner has to enable it again.
func AddAdapter(dataDir, source string, at Placement) (RegisteredAdapter, error) {
	source, m, err := inspectSource(dataDir, source)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	unlock, err := lockRegistry(dataDir)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	defer unlock()
	list, err := readEntries(dataDir)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	copied := &bundle{home: filepath.Join(dataDir, BundlesDir), id: m.ID}
	reg, err := place(copied, source, at)
	if err == nil {
		err = saveEntries(dataDir, append(without(list, reg.ID), registryEntry{reg: reg}))
	}
	if err != nil {
		copied.undo()
		return RegisteredAdapter{}, err
	}
	copied.settle(at)
	return reg, nil
}

// place pins the folder where it is, or a copy of it.
func place(copied *bundle, source string, at Placement) (RegisteredAdapter, error) {
	dir := source
	if at == Copied {
		var err error
		if dir, err = copied.install(source); err != nil {
			return RegisteredAdapter{}, err
		}
	}
	reg, err := pin(dir, at)
	switch {
	case err != nil:
		return RegisteredAdapter{}, err
	case reg.ID != copied.id:
		return RegisteredAdapter{}, ErrBundle // it changed while it was copied
	case at == Linked && othersCanWrite(reg):
		return RegisteredAdapter{}, fmt.Errorf("%w: other users can write to the folder or to a file of the adapter", ErrBundle)
	}
	return reg, nil
}

// othersCanWrite reports a linked adapter that another user could change. The
// mode of a file says nothing about that on Windows.
func othersCanWrite(reg RegisteredAdapter) bool {
	if runtime.GOOS == windowsOS {
		return false
	}
	names := []string{filepath.Join(reg.Dir, ManifestFile), reg.Dir}
	for name := reg.Entrypoint[0]; name != reg.Dir && within(name, reg.Dir); name = filepath.Dir(name) {
		names = append(names, name)
	}
	return slices.ContainsFunc(names, func(name string) bool {
		info, err := os.Stat(name)
		return err != nil || info.Mode().Perm()&othersWrite != 0
	})
}

func inspectSource(dataDir, source string) (string, Manifest, error) {
	abs, err := filepath.Abs(source)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return "", Manifest{}, fmt.Errorf("%w: no such folder", ErrManifest)
	}
	m, _, err := ReadManifest(abs)
	if err != nil {
		return "", Manifest{}, err
	}
	if _, err = findBinary(abs, m.Entrypoint[0]); err != nil {
		return "", Manifest{}, err
	}
	if err = os.MkdirAll(dataDir, privateDir); err != nil {
		return "", Manifest{}, ErrRegistryWrite
	}
	home, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		return "", Manifest{}, ErrRegistryWrite
	}
	if within(home, abs) || within(abs, filepath.Join(home, BundlesDir)) {
		return "", Manifest{}, fmt.Errorf("%w: it overlaps the data folder", ErrBundle)
	}
	return abs, m, nil
}

// within reports a path that is a folder or below it.
func within(name, dir string) bool {
	if runtime.GOOS == windowsOS {
		name, dir = strings.ToLower(name), strings.ToLower(dir)
	}
	rel, err := filepath.Rel(dir, name)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// EnableAdapter lets an adapter run from now on, as it was added.
func EnableAdapter(dataDir, id string) (RegisteredAdapter, error) {
	return changeAdapter(dataDir, id, func(reg *RegisteredAdapter) error {
		if err := VerifyDigest(*reg); err != nil {
			return err
		}
		if !reg.Enabled {
			reg.Enabled, reg.EnabledAt = true, time.Now().UTC()
		}
		return nil
	})
}

// DisableAdapter keeps an adapter from running until it is enabled again.
func DisableAdapter(dataDir, id string) (RegisteredAdapter, error) {
	return changeAdapter(dataDir, id, func(reg *RegisteredAdapter) error {
		reg.Enabled, reg.EnabledAt = false, time.Time{}
		return nil
	})
}

func changeAdapter(dataDir, id string, change func(*RegisteredAdapter) error) (RegisteredAdapter, error) {
	unlock, err := lockRegistry(dataDir)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	defer unlock()
	list, err := readEntries(dataDir)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	one, err := findEntry(list, id)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	if err = change(&one.reg); err != nil {
		return RegisteredAdapter{}, err
	}
	changed := one.reg // saving puts the list into order
	return changed, saveEntries(dataDir, list)
}

// RemoveAdapter takes an adapter off the registry, and its copy with it. A
// folder that was linked stays, and so does everything in the index. An entry
// that is damaged can go like any other.
func RemoveAdapter(dataDir, id string) (RegisteredAdapter, error) {
	unlock, err := lockRegistry(dataDir)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	defer unlock()
	list, err := readEntries(dataDir)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	i := slices.IndexFunc(list, func(e registryEntry) bool { return e.reg.ID == id })
	if i < 0 || id == "" {
		return RegisteredAdapter{}, ErrUnknownAdapter
	}
	gone := list[i].reg
	if err = saveEntries(dataDir, without(list, id)); err != nil {
		return RegisteredAdapter{}, err
	}
	if !gone.Linked {
		// The registry decides what runs. A copy that cannot go yet is only a
		// folder, and the next one of this name replaces it.
		_ = os.RemoveAll(filepath.Join(dataDir, BundlesDir, gone.ID))
	}
	return gone, nil
}

func lockRegistry(dataDir string) (func(), error) {
	if err := os.MkdirAll(dataDir, privateDir); err != nil {
		return nil, ErrRegistryWrite
	}
	lock := flock.New(filepath.Join(dataDir, registryLock), flock.SetPermissions(privateFile))
	locked, err := lock.TryLock()
	if err != nil {
		return nil, ErrRegistryWrite
	}
	if !locked {
		return nil, ErrRegistryBusy
	}
	return func() { _ = lock.Close() }, nil
}

func nonce() (string, error) {
	var b [nonceBytes]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

// writeWhole puts a private file into a folder at once: whoever reads it finds
// all of it or what was there before.
func writeWhole(dir, name string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	tag, err := nonce()
	if err != nil {
		return err
	}
	tmpName := tempPrefix + tag
	tmp, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, privateFile)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmpName) }()
	_, err = io.Copy(tmp, bytes.NewReader(data))
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return root.Rename(tmpName, name)
}
