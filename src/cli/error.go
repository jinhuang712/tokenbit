package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// An error goes to standard output as JSON, with its reason, and to standard
// error as one line. Neither repeats an argument or a path.

func handleQueryError(out *json.Encoder, stderr io.Writer, err error) int {
	if cycle, ok := errors.AsType[cycleError](err); ok {
		doc := map[string]any{"error": errCycle, "reason": cycle.Reason, "has_previous": cycle.HasPrevious}
		return encodeErrorDoc(out, stderr, doc, cycle.diagnostic(), exitError)
	}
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

const errCycle = "quota_cycle_unavailable"

// cycleError is the answer to a request for a cycle that nothing tells of. A
// report without figures could pass for one of no usage.
type cycleError struct{ index.QuotaCycle }

func (e cycleError) Error() string { return errCycle }

func (e cycleError) diagnostic() string {
	hint := `run "tokenbit windows" for each quota_cycle_group`
	if e.HasPrevious {
		hint = "--previous has the last completed one"
	}
	return "tokenbit: no such quota cycle: " + e.Reason + " (" + hint + ")"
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
	return encodeErrorDoc(out, stderr, map[string]any{"error": code}, diag, exit)
}

func encodeErrorDoc(out *json.Encoder, stderr io.Writer, doc map[string]any, diag string, exit int) int {
	doc["schema_version"], doc["message"] = schemaVersion, strings.TrimPrefix(diag, "tokenbit: ")
	_ = out.Encode(doc)
	if stderr != nil && diag != "" {
		_, _ = io.WriteString(stderr, diag+"\n")
	}
	return exit
}
