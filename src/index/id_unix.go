//go:build !windows

package index

import (
	"fmt"
	"os"
	"syscall"
)

func fileID(s os.FileInfo) string {
	v := s.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", v.Dev, v.Ino)
}
