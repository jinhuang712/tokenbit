// Package cli answers the commands of an agent, always as JSON.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	schemaVersion  = 3
	exitOK         = 0
	exitError      = 1
	exitInvalidArg = 2
	exitCanceled   = 130
	maxReportWeeks = 5200
	maxCycleOffset = 120
	defaultRows    = 50 // rows of a list, which a reader can still take in
	minValidYear   = 1
	maxValidYear   = 9999
)

// Run answers one command of the agent and gives the exit code.
func Run(args []string) int {
	if args[0] == "claude-statusline" {
		return claudeStatus(args[1:])
	}
	return query(args)
}

func signalContext() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-sigCh:
			signal.Stop(sigCh)
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		signal.Stop(sigCh)
		cancel()
		<-done
	}
}

func query(args []string) int {
	ctx, stop := signalContext()
	defer stop()
	return runQuery(ctx, args, os.Stdout, os.Stderr)
}

func runQuery(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	out := json.NewEncoder(stdout)
	norm, err := normalizeLeadingJSON(args)
	if err != nil {
		return handleQueryError(out, stderr, err)
	}
	if doc, handled, helpErr := resolveTopHelp(norm); handled {
		if helpErr != nil {
			return handleQueryError(out, stderr, helpErr)
		}
		return encodeJSONOutput(out, doc)
	}
	if run := withoutIndex(norm[0]); run != nil {
		return run(norm[1:], out, stderr)
	}
	q, err := parse(norm, time.Now().UTC())
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return runSubcommandHelp(out, stderr, norm)
		}
		return handleQueryError(out, stderr, err)
	}
	r, err := executeIndexedQuery(ctx, q)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = ctxErr
		}
		return handleQueryError(out, stderr, err)
	}
	return encodeJSONOutput(out, r)
}

// withoutIndex finds a command that never reads the index.
func withoutIndex(command string) func([]string, *json.Encoder, io.Writer) int {
	if command == "--version" || command == "-version" {
		return runVersion
	}
	return map[string]func([]string, *json.Encoder, io.Writer) int{
		versionCommand: runVersion,
		priceCommand:   runPrice,
		planCommand:    runPlan,
		paymentCommand: runPayment,
		billingCommand: runBilling,
		resetCommand:   runReset,
		aliasCommand:   runAlias,
		bindingCommand: runBinding,
		profileCommand: runProfile,
	}[command]
}

func runSubcommandHelp(out *json.Encoder, stderr io.Writer, args []string) int {
	doc, ok := commandHelp(args[0])
	if !ok {
		return handleQueryError(out, stderr, cliArgError{reason: "unknown command"})
	}
	return encodeJSONOutput(out, doc)
}

func encodeJSONOutput(out *json.Encoder, value any) int {
	if out.Encode(value) != nil {
		return exitError
	}
	return exitOK
}

func executeIndexedQuery(ctx context.Context, q index.Request) (index.Report, error) {
	dir, err := index.Folder()
	if err != nil {
		return index.Report{}, err
	}
	db, err := index.Open(dir, false)
	if err != nil {
		return index.Report{}, err
	}
	defer func() { _ = db.Close() }()
	return db.Query(ctx, q)
}

type parsedFlags struct {
	from  string
	until string
	week  int
}

func parse(args []string, now time.Time) (index.Request, error) {
	if len(args) == 0 {
		return index.Request{}, cliArgError{reason: "missing command"}
	}
	q := index.Request{Command: args[0], Now: now}
	fs := flag.NewFlagSet(q.Command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonFlag := &strictJSONFlag{command: q.Command}
	helpFlag := &strictHelpFlag{command: q.Command}
	fs.Var(jsonFlag, "json", "")
	fs.Var(helpFlag, "help", "")
	fs.Var(helpFlag, "h", "")
	var raw parsedFlags
	if err := bindCommandFlags(fs, &q, &raw); err != nil {
		return q, err
	}
	if err := parseCommandFlagSet(fs, args[1:], jsonFlag, helpFlag); err != nil {
		return q, err
	}
	if err := validateParsedRequest(&q, raw); err != nil {
		return q, err
	}
	if err := applyParsedBounds(&q, raw, now); err != nil {
		return q, err
	}
	return q, nil
}

func parseCommandFlagSet(fs *flag.FlagSet, args []string, jsonFlag *strictJSONFlag, helpFlag *strictHelpFlag) error {
	if err := fs.Parse(args); err != nil {
		if jsonFlag.err != nil {
			return jsonFlag.err
		}
		if helpFlag.err != nil {
			return helpFlag.err
		}
		return cliArgError{command: jsonFlag.command, reason: flagReason(fs, err)}
	}
	if fs.NArg() != 0 {
		return cliArgError{command: jsonFlag.command, reason: "unexpected positional arguments"}
	}
	if helpFlag.requested {
		return flag.ErrHelp
	}
	return nil
}

func bindCommandFlags(fs *flag.FlagSet, q *index.Request, raw *parsedFlags) error {
	switch q.Command {
	case "economics":
		bindEconomicsFlags(fs, q, raw)
	case "windows":
		fs.StringVar(&q.Account, "account", "", "")
		fs.StringVar(&q.Client, "client", "", "")
		fs.StringVar(&q.Profile, "profile", "", "")
		fs.StringVar(&q.Subscription, "subscription", "", "")
	case "status":
	case "discover":
		fs.IntVar(&q.Limit, "limit", defaultRows, "")
	case "models", "activity", "usage", "report":
		bindUsageFlags(fs, q, raw)
	default:
		return cliArgError{reason: "unknown command"}
	}
	return nil
}

func bindEconomicsFlags(fs *flag.FlagSet, q *index.Request, raw *parsedFlags) {
	fs.StringVar(&q.Subscription, "subscription", "", "")
	fs.StringVar(&q.Account, "account", "", "")
	fs.BoolVar(&q.Inferred, "include-inferred", false, "")
	fs.IntVar(&q.Cycle, "cycle", 0, "")
	fs.StringVar(&q.GoPlan, "go-plan", "", "")
	fs.StringVar(&q.GoModel, "go-model", "", "")
	fs.StringVar(&raw.from, "from", "", "")
	fs.StringVar(&raw.until, "until", "", "")
}

func bindUsageFlags(fs *flag.FlagSet, q *index.Request, raw *parsedFlags) {
	for name, v := range map[string]*string{
		"project": &q.Project, "session": &q.Session, "provider": &q.Provider,
		"client": &q.Client, "model": &q.Model, "subscription": &q.Subscription,
		"connection": &q.Connection, "account": &q.Account, "creator": &q.Creator,
		"profile": &q.Profile, "account-basis": &q.AccountBasis,
	} {
		fs.StringVar(v, name, "", "")
	}
	fs.BoolVar(&q.Inferred, "include-inferred", false, "")
	if q.Command == "report" {
		fs.IntVar(&raw.week, "week", 0, "")
		return
	}
	group := "session"
	if q.Command == "models" {
		group = "model"
	}
	fs.StringVar(&q.Group, "group-by", group, "")
	fs.StringVar(&raw.from, "from", "", "")
	fs.StringVar(&raw.until, "until", "", "")
	if q.Command != "models" {
		fs.IntVar(&q.Limit, "limit", defaultRows, "")
		fs.StringVar(&q.Sort, "sort", index.Sorts[0], "")
	}
}

func validateParsedRequest(q *index.Request, raw parsedFlags) error {
	if raw.week < 0 || raw.week > maxReportWeeks {
		return cliArgError{command: q.Command, reason: "--week out of range"}
	}
	if q.Command == "economics" {
		if err := validateEconomicsFlags(q, raw); err != nil {
			return err
		}
	}
	if q.Client != "" && !meter.Known(q.Client) {
		return cliArgError{command: q.Command, reason: "unknown client"}
	}
	if q.Limit < 0 {
		return cliArgError{command: q.Command, reason: "--limit out of range"}
	}
	if q.Sort != "" && !slices.Contains(index.Sorts, q.Sort) {
		return cliArgError{command: q.Command, reason: "--sort is recent, tokens or cost"}
	}
	return validateGroupBy(q)
}

func validateGroupBy(q *index.Request) error {
	if q.Command == "models" {
		if q.Group != "model" && q.Group != "route" {
			return cliArgError{command: q.Command, reason: "invalid --group-by value"}
		}
		return nil
	}
	if q.Group == "total" {
		q.Group = ""
	}
	if q.Group != "" && !slices.Contains(index.Groups, q.Group) {
		return cliArgError{command: q.Command, reason: "invalid --group-by value"}
	}
	return nil
}

func validateEconomicsFlags(q *index.Request, raw parsedFlags) error {
	if q.Cycle < 0 || q.Cycle > maxCycleOffset {
		return cliArgError{command: q.Command, reason: "--cycle out of range"}
	}
	if (raw.from == "") != (raw.until == "") || raw.from != "" && q.Cycle != 0 {
		return cliArgError{command: q.Command, reason: "--from and --until must be paired and cannot combine with --cycle"}
	}
	if (q.GoPlan == "") != (q.GoModel == "") {
		return cliArgError{command: q.Command, reason: "--go-plan and --go-model must be paired"}
	}
	if q.GoPlan == "" {
		return nil
	}
	if q.Account == "" || q.Cycle > 0 || !slices.Contains(meter.GoModels(q.GoPlan), q.GoModel) || q.Subscription != "" && q.Subscription != "opencode-go" {
		return cliArgError{command: q.Command, reason: "invalid OpenCode Go parameters"}
	}
	q.Subscription = "opencode-go"
	return nil
}
