//go:build windows

package quota

import "testing"

func TestKillProcessGroupNilSafe(t *testing.T) {
	if err := killProcessGroup(nil); err != nil {
		t.Fatalf("unexpected error for nil cmd: %v", err)
	}
}
