//go:build !windows

package index

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func openRegularNoBlock(path string) (*os.File, os.FileInfo, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, errors.New("not_regular_file")
	}
	return f, info, nil
}

func openRegularInRoot(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	lstat, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !lstat.Mode().IsRegular() {
		return nil, nil, errors.New("not_regular_file")
	}
	f, err := root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, lstat) {
		_ = f.Close()
		return nil, nil, errors.New("replaced_file")
	}
	return f, info, nil
}
