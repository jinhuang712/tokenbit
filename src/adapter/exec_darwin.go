package adapter

import (
	"context"
	"os/exec"
)

const (
	sandboxTool = "/usr/bin/sandbox-exec"

	// The adapter may write to the folder of its run and nowhere else, and there
	// not to its own program, which was checked just before. The other
	// rules keep it from having somebody outside of the sandbox act for it: open
	// and Apple events reach any app, launchd starts jobs, and the settings of
	// the user are written by a service.
	runProfile = `(version 1)
(allow default)
(deny file-write*)
(allow file-write* (subpath (param "DIR")) (literal "/dev/null"))
(deny file-write* (literal (param "BIN")))
(deny user-preference-write)
(deny lsopen)
(deny appleevent-send)
(deny distributed-notification-post)
(deny job-creation)`

	// Unix sockets lead to other programs, such as Docker. The one that is left
	// is where the system looks up the names of hosts.
	onlineProfile = runProfile + `
(deny network* (local unix) (remote unix))
(allow network-outbound (literal "/private/var/run/mDNSResponder"))`

	// Whatever is not an online query has no network at all, and cannot ask for
	// a name either, which could tell somebody something. This does not build on
	// the profile above: its exception would count for more than this rule.
	offlineProfile = runProfile + `
(deny network*)`
)

// IsolationLevel names how a run is kept apart on this system.
func IsolationLevel() string { return "macos_sandbox" }

// SystemIsolation says what this system enforces.
func SystemIsolation() Isolation {
	return Isolation{Level: IsolationLevel(), BlocksWrites: true, BlocksNetwork: true, BlocksLaunch: true, EndsGroup: true}
}

func isolatedCommand(ctx context.Context, dir string, to reach, entry []string) *exec.Cmd {
	profile := offlineProfile
	if to == online {
		profile = onlineProfile
	}
	cmd := exec.CommandContext(ctx, sandboxTool)
	cmd.Args = append(cmd.Args, "-D", "DIR="+dir, "-D", "BIN="+entry[0], "-p", profile)
	cmd.Args = append(cmd.Args, entry...)
	return cmd
}
