//go:build !darwin

package adapter

import "os"

func cloneDBFile(*os.File, string) bool { return false }
