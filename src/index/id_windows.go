package index

import (
	"os"
	"strconv"
	"syscall"
)

func fileID(s os.FileInfo) string {
	v := s.Sys().(*syscall.Win32FileAttributeData)
	return strconv.FormatInt(v.CreationTime.Nanoseconds(), 10)
}
