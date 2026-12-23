//go:build !darwin && !windows

package adapter

import "os"

func dbChangeTime(*os.File) (int64, error) { return 0, nil }
