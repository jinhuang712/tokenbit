// Command console is tokenbit.com, which stands beside Tokenbit.exe on
// Windows. A terminal shows nothing that a program with a window prints, so
// this one runs it and passes on what it says. Windows prefers .com to .exe,
// so "tokenbit" in a terminal means this file.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

const program = "Tokenbit.exe"

func main() {
	code, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "tokenbit:", err)
	}
	os.Exit(code)
}

func run(args []string) (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 1, err
	}
	cmd := &exec.Cmd{Path: filepath.Join(filepath.Dir(self), program), Args: append([]string{program}, args...)}
	// Without a command it is the window that is wanted, which goes on alone.
	if len(args) == 0 {
		if err := cmd.Start(); err != nil {
			return 1, err
		}
		return 0, cmd.Process.Release()
	}
	// Wrapped, they reach the program as pipes and not as a console, which a
	// program with a window cannot write to.
	cmd.Stdin = os.Stdin
	cmd.Stdout = struct{ io.Writer }{os.Stdout}
	cmd.Stderr = struct{ io.Writer }{os.Stderr}
	err = cmd.Run()
	if ended, ok := errors.AsType[*exec.ExitError](err); ok {
		return ended.ExitCode(), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}
