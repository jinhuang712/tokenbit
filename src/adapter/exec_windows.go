package adapter

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// maxJobProcesses bounds a run together with everything that it starts.
const maxJobProcesses = 16

// IsolationLevel names how a run is kept apart on this system.
func IsolationLevel() string { return "windows_job" }

// SystemIsolation says what this system enforces. A job object ends the whole
// tree of processes. It keeps nobody from writing files or going online.
func SystemIsolation() Isolation {
	return Isolation{Level: IsolationLevel(), EndsGroup: true, EndsTree: true}
}

// isolatedCommand runs the very file that was verified. The package os/exec would
// resolve its name once more, by the extensions in PATHEXT.
func isolatedCommand(ctx context.Context, _ string, _ reach, entry []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, entry[0], entry[1:]...) // #nosec G204 -- the owner added this program, and this copy has just been checked
	cmd.Path, cmd.Err = entry[0], nil
	return cmd
}

// systemEnvironment is all that a run knows of the environment.
func systemEnvironment(dir string) []string {
	env := []string{"TMP=" + dir, "TEMP=" + dir}
	for _, name := range []string{"SystemRoot", "SystemDrive", "windir", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "ProgramData"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	if root := os.Getenv("SystemRoot"); root != "" {
		env = append(env, "PATH="+filepath.Join(root, "System32")+";"+root, "ComSpec="+filepath.Join(root, "System32", "cmd.exe"))
	}
	return env
}

// job holds the processes of one run. Closing its handle ends them all.
type job struct {
	mu     sync.Mutex
	handle windows.Handle
}

func newJob() (*job, error) {
	handle, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	j := &job{handle: handle}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
		LimitFlags:         windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS,
		ActiveProcessLimit: maxJobProcesses,
	}}
	if _, err = windows.SetInformationJobObject(handle, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		j.close()
		return nil, err
	}
	return j, nil
}

func (j *job) close() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.handle != 0 {
		_ = windows.CloseHandle(j.handle)
		j.handle = 0
	}
}

func (j *job) take(p *os.Process) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.handle == 0 {
		return errors.New("job_closed")
	}
	var failed error
	err := p.WithHandle(func(handle uintptr) { failed = windows.AssignProcessToJobObject(j.handle, windows.Handle(handle)) })
	return errors.Join(err, failed)
}

// startIsolated starts a run inside a job. The process waits until the job has
// it, so that nothing that it starts can be outside.
func startIsolated(cmd *exec.Cmd) (func(), error) {
	j, err := newJob()
	if err != nil {
		return nil, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW}
	cmd.Cancel = func() error {
		j.close()
		return cmd.Process.Kill() // in case the job does not have it yet
	}
	if err = cmd.Start(); err != nil {
		j.close()
		return nil, err
	}
	if err = j.take(cmd.Process); err == nil {
		err = resume(cmd.Process.Pid)
	}
	if err != nil {
		j.close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	return j.close, nil
}

// resume lets the only thread of a process that was started suspended go on.
func resume(pid int) error {
	owner, err := strconv.ParseUint(strconv.Itoa(pid), 10, 32)
	if err != nil {
		return err
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if uint64(entry.OwnerProcessID) == owner {
			return resumeThread(entry.ThreadID)
		}
	}
	return err
}

func resumeThread(id uint32) error {
	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, id)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(thread) }()
	_, err = windows.ResumeThread(thread)
	return err
}
