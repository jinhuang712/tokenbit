package adapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Every run of an adapter is one short process: it gets one request, answers
// and ends. How it is kept apart from the rest is the matter of each system.

const (
	maxStdout = 16 << 20
	maxStderr = 64 << 10
	exitGrace = time.Second // for pipes that a child still holds

	removalTries = 10
	removalPause = 50 * time.Millisecond
)

// How long a run may take, by what it is asked for.
const (
	discoverTime    = 10 * time.Second
	usageTime       = 30 * time.Second
	quotaLocalTime  = 15 * time.Second
	quotaActiveTime = 20 * time.Second
)

var runTimeouts = map[string]time.Duration{
	CapDiscover: discoverTime, CapUsage: usageTime, CapQuotaLocal: quotaLocalTime, CapQuotaActive: quotaActiveTime,
}

// reach says whom a run may speak to.
type reach int

const (
	offline reach = iota
	online        // which only the check of a quota is
)

func reachOf(op string) reach {
	if op == CapQuotaActive {
		return online
	}
	return offline
}

// The ways in which a run can fail. None of them holds what the adapter wrote.
var (
	ErrUnsupported   = errors.New("unsupported_operation")
	ErrStart         = errors.New("adapter_start_failed")
	ErrTimeout       = errors.New("adapter_timeout")
	ErrOutputLimit   = errors.New("adapter_output_limit")
	ErrAdapterFailed = errors.New("adapter_failed")
)

// Isolation says how the runs of adapters are kept apart on this system. Where
// a limit is not enforced, the adapter is only asked to respect it. No system
// holds a run to its read scopes, or an online query to the hosts of its
// manifest: those are there for the owner to judge.
type Isolation struct {
	Level         string `json:"level"`
	BlocksWrites  bool   `json:"blocks_writes"`
	BlocksNetwork bool   `json:"blocks_offline_network"`
	BlocksLaunch  bool   `json:"blocks_app_launch"`  // no other app and no service acts for it
	EndsGroup     bool   `json:"ends_process_group"` // with the run, and what it started
	EndsTree      bool   `json:"ends_process_tree"`  // also a child that left the group
}

// ErrorCode names a failure for the index and the interface. It never holds a
// text of the adapter.
func ErrorCode(err error) string {
	for _, known := range []error{
		ErrDigestMismatch, ErrUnsupported, ErrStart, ErrTimeout, ErrOutputLimit, ErrAdapterFailed, ErrProtocol, ErrSnapshot, ErrCursor, ErrResult,
		ErrManifest, ErrBundle, ErrBinary, ErrRegistryBusy, ErrRegistryWrite, ErrRegistry, ErrUnknownAdapter, ErrInbox, ErrInboxFull, ErrScaffold,
	} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return ErrAdapterFailed.Error()
}

// cappedOutput keeps the output of a run up to a limit, and tells once when
// there is more. It takes the rest without keeping it. The buffer has a name,
// since an embedded one would be filled past the limit by its own ReadFrom.
type cappedOutput struct {
	kept bytes.Buffer
	most int
	over func()
	full bool
}

func (c *cappedOutput) Write(p []byte) (int, error) {
	room := c.most - c.kept.Len()
	if len(p) <= room {
		return c.kept.Write(p)
	}
	_, _ = c.kept.Write(p[:room])
	if !c.full {
		c.full = true
		c.over()
	}
	return len(p), nil
}

// execute runs an adapter once, from a copy that is still what was approved. Only
// an online query gets the variables that the owner allowed.
func execute(ctx context.Context, reg RegisteredAdapter, op string, input []byte) ([]byte, error) {
	if !reg.Manifest.Can(op) || runTimeouts[op] == 0 {
		return nil, ErrUnsupported
	}
	dir, remove, err := workFolder()
	if err != nil {
		return nil, ErrStart
	}
	defer remove()
	entry, err := launchable(reg, dir)
	if err != nil {
		return nil, err
	}
	work, cancel := context.WithTimeout(ctx, runTimeouts[op])
	defer cancel()
	cmd := isolatedCommand(work, dir, reachOf(op), entry)
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, systemEnvironment(dir), exitGrace
	if reachOf(op) == online {
		cmd.Env = append(cmd.Env, allowedEnvironment(reg.EnvAllow)...)
	}
	out := &cappedOutput{most: maxStdout, over: cancel}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(input), out, &cappedOutput{most: maxStderr, over: func() {}}
	finish, err := startIsolated(cmd)
	if err != nil {
		return nil, runFailure(ctx, work, out, ErrStart)
	}
	err = cmd.Wait()
	finish() // ends whatever it left running
	if err != nil || out.full {
		return nil, runFailure(ctx, work, out, exitFailure(err))
	}
	return out.kept.Bytes(), nil
}

// runFailure tells why a run ended: the caller, a limit or the adapter itself.
func runFailure(ctx, work context.Context, out *cappedOutput, other error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case out.full:
		return ErrOutputLimit
	case errors.Is(work.Err(), context.DeadlineExceeded):
		return ErrTimeout
	}
	return other
}

func exitFailure(err error) error {
	if ended, ok := errors.AsType[*exec.ExitError](err); ok && ended.ExitCode() > 0 {
		return fmt.Errorf("%w: exit code %d", ErrAdapterFailed, ended.ExitCode())
	}
	return ErrAdapterFailed
}

// workFolder is where a run may write. It goes when the run ends, on Windows
// maybe a moment later: the program in it stays locked until its process is gone.
func workFolder() (string, func(), error) {
	tmp, err := os.MkdirTemp("", "tokenbit-adapter-*")
	if err != nil {
		return "", nil, err
	}
	remove := func() {
		for range removalTries {
			if os.RemoveAll(tmp) == nil {
				return
			}
			time.Sleep(removalPause)
		}
	}
	dir, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		remove()
		return "", nil, err
	}
	return dir, remove, nil
}

func allowedEnvironment(names []string) []string {
	var out []string
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok && safeEnv(name) {
			out = append(out, name+"="+value)
		}
	}
	return out
}
