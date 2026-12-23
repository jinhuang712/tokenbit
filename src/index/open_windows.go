//go:build windows

package index

import (
	"errors"
	"os"
	"path/filepath"
)

func openRegularNoBlock(path string) (*os.File, os.FileInfo, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	return openRegularInRoot(root, filepath.Base(path))
}

func openRegularInRoot(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("not_regular_file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	current, err := f.Stat()
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(current, info) {
		_ = f.Close()
		return nil, nil, errors.New("replaced_file")
	}
	return f, current, nil
}
