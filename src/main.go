// Command tokenbit is a window for the user and a command for the agent.
package main

import (
	"os"

	"github.com/jinhuang712/tokenbit/src/cli"
	"github.com/jinhuang712/tokenbit/src/desktop"
)

func main() {
	if len(os.Args) > 1 {
		os.Exit(cli.Run(os.Args[1:]))
	}
	if err := desktop.Run(); err != nil {
		_, _ = os.Stderr.WriteString("Tokenbit: desktop unavailable\n")
		os.Exit(1)
	}
}
