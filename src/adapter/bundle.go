package adapter

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// ErrBundle reports a folder that cannot be copied.
var ErrBundle = errors.New("invalid_bundle")

const (
	megabyte       = 1 << 20
	maxBundleSize  = 512 * megabyte
	maxBundleFiles = 4096
	tempPrefix     = ".tmp-"
	ownExecutable  = 0o700
)

// bundle is the copy of an adapter in the data folder. A new copy stands beside
// the old one until the registry knows it.
type bundle struct {
	home, id string
	old      string // the copy that was there before, under another name
	placed   bool
}

func (b *bundle) path() string { return filepath.Join(b.home, b.id) }

// install copies a folder and puts the copy into its place.
func (b *bundle) install(source string) (string, error) {
	tag, err := nonce()
	if err != nil || os.MkdirAll(b.home, privateDir) != nil {
		return "", ErrRegistryWrite
	}
	staged := filepath.Join(b.home, tempPrefix+tag)
	defer func() { _ = os.RemoveAll(staged) }()
	if err = copyFolder(source, staged); err != nil {
		return "", err
	}
	old := filepath.Join(b.home, tempPrefix+"old-"+tag)
	switch err = os.Rename(b.path(), old); {
	case err == nil:
		b.old = old
	case !errors.Is(err, fs.ErrNotExist):
		return "", ErrRegistryBusy // Windows keeps the folder of a program that runs
	}
	if os.Rename(staged, b.path()) != nil {
		b.undo()
		return "", ErrRegistryWrite
	}
	b.placed = true
	return b.path(), nil
}

// undo brings the earlier copy back.
func (b *bundle) undo() {
	if b.placed {
		_ = os.RemoveAll(b.path())
	}
	if b.old != "" {
		_ = os.Rename(b.old, b.path())
	}
}

// settle drops the earlier copy, also where a linked folder took its place.
func (b *bundle) settle(at Placement) {
	if b.old != "" {
		_ = os.RemoveAll(b.old)
	}
	if at == Linked {
		_ = os.RemoveAll(b.path())
	}
}

type folderCopy struct {
	from, to *os.Root
	files    int
	size     int64
}

// copyFolder copies plain files and folders. A link would let the copy change
// from outside.
func copyFolder(from, to string) error {
	err := copyInto(from, to)
	if err != nil && !errors.Is(err, ErrBundle) {
		return fmt.Errorf("%w: it cannot be copied", ErrBundle)
	}
	return err
}

func copyInto(from, to string) error {
	source, err := os.OpenRoot(from)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	if err = os.Mkdir(to, privateDir); err != nil {
		return err
	}
	target, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer func() { _ = target.Close() }()
	c := &folderCopy{from: source, to: target}
	return fs.WalkDir(source.FS(), ".", c.visit)
}

func (c *folderCopy) visit(slashed string, d fs.DirEntry, err error) error {
	if err != nil || slashed == "." {
		return err
	}
	name := filepath.FromSlash(slashed)
	if d.IsDir() {
		if d.Name() == ".git" {
			return fs.SkipDir
		}
		return c.to.Mkdir(name, privateDir)
	}
	if !d.Type().IsRegular() {
		return fmt.Errorf("%w: it holds a link or another special file", ErrBundle)
	}
	if c.files++; c.files > maxBundleFiles {
		return fmt.Errorf("%w: more than %d files", ErrBundle, maxBundleFiles)
	}
	n, err := c.file(name, maxBundleSize-c.size)
	c.size += n
	return err
}

// file copies one file that may take up so much room.
func (c *folderCopy) file(name string, room int64) (n int64, err error) {
	src, err := c.from.Open(name)
	if err != nil {
		return 0, err
	}
	defer func() { _ = src.Close() }()
	info, err := src.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return 0, fmt.Errorf("%w: it changed while it was copied", ErrBundle)
	}
	perm := fs.FileMode(privateFile)
	if info.Mode().Perm()&0o111 != 0 {
		perm = ownExecutable
	}
	dst, err := c.to.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return 0, err
	}
	n, err = io.Copy(dst, io.LimitReader(src, room+1))
	err = errors.Join(err, dst.Close())
	if err == nil && n > room {
		err = fmt.Errorf("%w: larger than %d MB", ErrBundle, maxBundleSize/megabyte)
	}
	return n, err
}
