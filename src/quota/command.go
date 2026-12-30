package quota

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Both official tools can write caches on startup. Without OS enforcement we
// cannot guarantee that the selected profile and its credentials stay intact.
func command(ctx context.Context, name string, args ...string) (*exec.Cmd, func(), error) {
	if runtime.GOOS != "darwin" {
		return nil, nil, errors.New("unsupported_platform")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	exe, searchPath, err := lookupQuotaBinary(home, name)
	if err != nil {
		return nil, nil, err
	}
	root, removeTmp, err := createQuotaSandboxDir()
	if err != nil {
		return nil, nil, err
	}
	policy := quotaSandboxPolicy(name, args)
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec")
	cmd.Args = append(cmd.Args, "-D", "DIR="+root, "-D", "AUTH="+filepath.Join(root, "auth.json"), "-p", policy, exe)
	cmd.Args = append(cmd.Args, args...)
	cmd.Dir = root
	cmd.WaitDelay = time.Second
	isolateProcessGroup(cmd)
	cmd.Env = []string{
		"PATH=" + strings.Join(searchPath, string(os.PathListSeparator)),
		"HOME=" + home, "XDG_CACHE_HOME=" + root, "TMPDIR=" + root, "TMP=" + root, "TEMP=" + root, "LANG=en_US.UTF-8",
	}
	cleanup := func() {
		_ = killProcessGroup(cmd)
		removeTmp()
	}
	return cmd, cleanup, nil
}

func lookupQuotaBinary(home, name string) (string, []string, error) {
	if name != "agy" && name != "codex" && name != "claude" {
		return "", nil, exec.ErrNotFound
	}
	dirs := append(filepath.SplitList(os.Getenv("PATH")), "/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local", "bin"))
	if name == "codex" {
		dirs = append(dirs, "/Applications/Codex.app/Contents/Resources")
	}
	var path []string
	var exe string
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			continue
		}
		path = append(path, d)
		if exe == "" {
			exe, _ = exec.LookPath(filepath.Join(d, name))
		}
	}
	if exe == "" {
		return "", nil, exec.ErrNotFound
	}
	return exe, path, nil
}

func createQuotaSandboxDir() (string, func(), error) {
	tmp, err := os.MkdirTemp("", "tokenbit-quota-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }
	root, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return root, cleanup, nil
}

func quotaSandboxPolicy(name string, args []string) string {
	policy := `(version 1)
 (allow default)
 (deny file-write*)
 (allow file-write* (subpath (param "DIR")) (literal "/dev/null"))
 (deny file-write* (literal (param "AUTH")))`
	if name == "agy" && len(args) == 1 && args[0] == "--help" {
		policy += " (deny network*)"
	}
	return policy
}

// startFailure is why a tool could not be started.
func startFailure(ctx context.Context, err error) string {
	if errors.Is(err, exec.ErrNotFound) {
		return commandFailure(ctx, "client_missing")
	}
	return commandFailure(ctx, "provider_unavailable")
}

func commandFailure(ctx context.Context, code string) string {
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return "timeout"
	case context.Canceled:
		return "canceled"
	default:
		return code
	}
}
