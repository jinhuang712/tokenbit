package cli

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"

	"github.com/jinhuang712/tokenbit/src/index"
)

// Ingest is separate from the read-only query interface. Never echo stdin,
// arguments, or system errors on a Claude Code status line.
func claudeStatus(args []string) int {
	ctx, stop := signalContext()
	defer stop()
	return runClaudeStatus(ctx, args, os.Stdin, os.Stdout, os.Stderr)
}

func runClaudeStatus(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("claude-statusline", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	profile := flags.String("profile", "", "")
	account := flags.String("account", "", "")
	if flags.Parse(args) != nil || flags.NArg() != 0 || *profile == "" || *account == "" {
		return exitInvalidArg
	}
	dir, err := index.Folder()
	if err != nil {
		return exitError
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return exitError
	}
	db, err := index.Open(dir, false)
	if err != nil {
		return exitError
	}
	defer func() { _ = db.Close() }()
	text, err := db.ClaudeStatus(ctx, index.Roots(home), *account, *profile, stdin)
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return exitCanceled
		}
		_, _ = io.WriteString(stderr, "Tokenbit: "+err.Error()+"\n")
		return exitError
	}
	if _, err = io.WriteString(stdout, text+"\n"); err != nil {
		return exitError
	}
	return exitOK
}
