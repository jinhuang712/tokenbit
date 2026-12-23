//go:build !windows

package quota

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func claudePrivateDir(path string, create bool) error {
	if create {
		if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || !claudePrivateMode(info) {
		return errClaudeInvalid
	}
	return nil
}

func claudePrivateMode(info os.FileInfo) bool {
	return info.Mode().Perm()&0077 == 0
}

func openClaudeCapture(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

func createClaudeTemp(dir string) (*os.File, error) { return os.CreateTemp(dir, ".claude-*") }
