//go:build !windows

package adapter

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// systemEnvironment is all that a run knows of the environment.
func systemEnvironment(dir string) []string {
	env := []string{
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8",
		"TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir, "XDG_CACHE_HOME=" + dir,
	}
	if home, err := os.UserHomeDir(); err == nil {
		env = append(env, "HOME="+home)
	}
	return env
}

// startIsolated starts a run in a process group of its own, and gives the way
// to end all of that group. A child that calls setsid leaves the group and goes
// on, still inside of the sandbox where there is one.
func startIsolated(cmd *exec.Cmd) (func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return endGroup(cmd) }
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() { _ = endGroup(cmd) }, nil
}

func endGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return cmd.Process.Kill()
	}
	return nil
}
