package adapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// An adapter runs only as the owner approved it: its manifest still says what
// the registry says, and its program still has the bytes that were pinned.

const ownProgram = 0o500 // the copy that a run starts, which nobody changes

// VerifyDigest checks that the manifest and the program are still those that
// the owner added.
func VerifyDigest(reg RegisteredAdapter) error {
	if err := verifyManifest(reg); err != nil {
		return err
	}
	return verifyProgram(reg, io.Discard)
}

// verifyManifest compares the registry with the pinned bytes of the manifest.
// The registry holds a copy of all that the manifest allows, and somebody could
// widen both of these by hand. The bytes in the folder have their own digest.
func verifyManifest(reg RegisteredAdapter) error {
	if !reg.valid() {
		return ErrRegistry
	}
	data, err := readBounded(filepath.Join(reg.Dir, ManifestFile), maxManifestSize)
	if err != nil || digestOf(data) != reg.ManifestSHA256 {
		return fmt.Errorf("%w: manifest", ErrDigestMismatch)
	}
	pinned, err := DecodeManifest(data)
	if err != nil || !pinned.same(reg.Manifest) {
		return fmt.Errorf("%w: the registry allows something else than the manifest", ErrDigestMismatch)
	}
	return nil
}

// same compares every part of two manifests, as the registry writes them down:
// a list without an entry is one that is not there.
func (m Manifest) same(other Manifest) bool {
	a, errA := m.plain()
	b, errB := other.plain()
	return errors.Join(errA, errB) == nil && bytes.Equal(a, b)
}

func (m Manifest) plain() ([]byte, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var again Manifest // what is empty is gone once it was written and read
	if err = json.Unmarshal(data, &again); err != nil {
		return nil, err
	}
	return json.Marshal(again)
}

// verifyProgram passes the bytes of the program on, and tells whether they are
// the pinned ones. Until then nobody may use them.
func verifyProgram(reg RegisteredAdapter, to io.Writer) error {
	name, err := findBinary(reg.Dir, reg.Manifest.Entrypoint[0])
	if err != nil || name != reg.Entrypoint[0] {
		return fmt.Errorf("%w: binary", ErrDigestMismatch)
	}
	sum, err := readProgram(reg.Dir, name, to)
	if err != nil {
		return ErrStart // a disk that fails says nothing about the program
	}
	if sum != reg.BinarySHA256 {
		return fmt.Errorf("%w: binary", ErrDigestMismatch)
	}
	return nil
}

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// readProgram reads a program of the folder dir once, and nothing outside of
// it. It gives the digest of just the bytes that it passed on, and none for a
// file that is too large to be a program.
func readProgram(dir, name string, to io.Writer) (string, error) {
	rel, err := filepath.Rel(dir, name)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(h, to), io.LimitReader(f, maxBinarySize+1))
	if err != nil || n > maxBinarySize {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// launchable puts a copy of the program into the folder of a run, checks what
// it copied, and gives the command that starts this copy. The file of the
// adapter itself never runs: it could change after its bytes were read.
func launchable(reg RegisteredAdapter, dir string) ([]string, error) {
	if err := verifyManifest(reg); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrStart
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(reg.Entrypoint[0]) // on Windows this is an .exe
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, privateFile)
	if err != nil {
		return nil, ErrStart
	}
	err = verifyProgram(reg, f)
	if closed := f.Close(); err == nil && closed != nil {
		err = ErrStart
	}
	if err == nil && runtime.GOOS != windowsOS && root.Chmod(name, ownProgram) != nil {
		err = ErrStart
	}
	if err != nil {
		return nil, err
	}
	return append([]string{filepath.Join(dir, name)}, reg.Entrypoint[1:]...), nil
}
