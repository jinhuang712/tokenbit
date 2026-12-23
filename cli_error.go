package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

// An error goes to standard output as JSON, with its reason, and to standard
// error as one line. Neither repeats an argument or a path.

func handleQueryError(out *json.Encoder, stderr io.Writer, err error) int {
	switch {
	case errors.Is(err, context.Canceled):
		return encodeQueryError(out, stderr, "canceled", "tokenbit: query canceled", exitCanceled)
	case errors.Is(err, index.ErrFilter):
		return encodeQueryError(out, stderr, "invalid_arguments", argDiagnostic(err), exitInvalidArg)
	case errors.Is(err, meter.ErrSettings):
		return encodeQueryError(out, stderr, meter.ErrSettings.Error(), "tokenbit: local settings are missing or invalid (open Tokenbit desktop once, then retry)", exitError)
	case errors.Is(err, index.ErrNotIndexed):
		return encodeQueryError(out, stderr, err.Error(), "tokenbit: local index not initialized (open Tokenbit desktop to build the index)", exitError)
	case errors.Is(err, index.ErrSession):
		return encodeQueryError(out, stderr, err.Error(), "tokenbit: session not found", exitError)
	default:
		return encodeQueryError(out, stderr, "index_unavailable", "tokenbit: local index unavailable", exitError)
	}
}

func argDiagnostic(err error) string {
	if argErr, ok := errors.AsType[cliArgError](err); ok {
		return argErr.diagnostic()
	}
	return `tokenbit: invalid arguments (run "tokenbit help" for usage)`
}

// flagReason names the flag that the flag package stopped at, if the command
// has it. The text of the package itself repeats what was typed.
func flagReason(fs *flag.FlagSet, err error) string {
	text := err.Error()
	if _, name, ok := strings.Cut(text, "flag needs an argument: -"); ok && fs.Lookup(name) != nil {
		return "--" + name + " needs a value"
	}
	for _, before := range [...]string{`" for flag -`, `" for -`} { // the second one is of switches
		_, after, _ := strings.CutLast(text, before)
		if name, _, _ := strings.Cut(after, ":"); fs.Lookup(name) != nil {
			return "--" + name + " does not take this value"
		}
	}
	return "unknown flag"
}

func encodeQueryError(out *json.Encoder, stderr io.Writer, code, diag string, exit int) int {
	_ = out.Encode(map[string]any{"schema_version": schemaVersion, "error": code, "message": strings.TrimPrefix(diag, "tokenbit: ")})
	if stderr != nil && diag != "" {
		_, _ = io.WriteString(stderr, diag+"\n")
	}
	return exit
}
