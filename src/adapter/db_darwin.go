package adapter

import (
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

func cloneDBFile(src *os.File, dest string) bool {
	// Same-volume APFS clones avoid copying the payload on every WAL change.
	err := unix.Fclonefileat(int(src.Fd()), unix.AT_FDCWD, dest, unix.CLONE_NOOWNERCOPY)
	runtime.KeepAlive(src)
	return err == nil
}

func dbChangeTime(src *os.File) (int64, error) {
	var info unix.Stat_t
	err := unix.Fstat(int(src.Fd()), &info)
	runtime.KeepAlive(src)
	return info.Ctim.Nano(), err
}
