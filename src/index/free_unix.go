//go:build !windows

package index

import "golang.org/x/sys/unix"

// freeSpace is how much a folder can still take, in bytes.
func freeSpace(dir string) (uint64, error) {
	var disk unix.Statfs_t
	if err := unix.Statfs(dir, &disk); err != nil {
		return 0, err
	}
	return disk.Bavail * uint64(disk.Bsize), nil
}
