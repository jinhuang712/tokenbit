//go:build !darwin && !windows

package adapter

import (
	"context"
	"os/exec"
)

// IsolationLevel names how a run is kept apart on this system.
func IsolationLevel() string { return "process_group" }

// SystemIsolation says what this system enforces.
func SystemIsolation() Isolation {
	return Isolation{Level: IsolationLevel(), EndsGroup: true}
}

func isolatedCommand(ctx context.Context, _ string, _ reach, entry []string) *exec.Cmd {
	return exec.CommandContext(ctx, entry[0], entry[1:]...) // #nosec G204 -- the owner added this program, and this copy has just been checked
}
