//go:build !windows

package quota

import (
	"os"

	"golang.org/x/sys/unix"
)

func openGoAuth(path string) (*os.File, error) {
	// A file replaced with a FIFO between stat and open must never block.
	return os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
}
