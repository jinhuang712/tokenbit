//go:build !windows

package adapter

import (
	"os"

	"golang.org/x/sys/unix"
)

func openDBSource(path string) (*os.File, error) {
	// Refuse symlinks and non-regular FIFOs swapped in after Lstat.
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}
