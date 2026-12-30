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
	schemaVersion  = index.SchemaVersion
	exitOK         = 0
	exitError      = 1
	exitInvalidArg = 2
	exitCanceled   = 130
	maxReportWeeks = 5200
	defaultRows    = 50 // rows of a list, which a reader can still take in
	minValidYear   = 1
	maxValidYear   = 9999

	billingCycleFlag = "billing-cycle"
	quotaCycleFlag   = "quota-cycle"
	previousFlag     = "previous"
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
	if run := withoutIndex(ctx, norm[0]); run != nil {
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

// withoutIndex finds a command that needs no index.
func withoutIndex(ctx context.Context, command string) func([]string, *json.Encoder, io.Writer) int {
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
		adapterCommand: func(args []string, out *json.Encoder, stderr io.Writer) int {
			return runAdapter(ctx, args, out, stderr)
		},
		ingestCommand: func(args []string, out *json.Encoder, stderr io.Writer) int {
			return runIngest(ctx, args, os.Stdin, out, stderr)
		},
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
	r, err := db.Query(ctx, q)
	if err == nil && r.Cycle != nil && !r.Cycle.Available {
		err = cycleError{*r.Cycle}
	}
	return r, err
}

type parsedFlags struct {
	from     string
	until    string
	week     int
	previous bool
	given    []string // the names of the flags, also of those that were set to their default
}

func (raw parsedFlags) has(names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return slices.Contains(raw.given, name) })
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
	fs.Visit(func(f *flag.Flag) { raw.given = append(raw.given, f.Name) })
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
	fs.IntVar(&q.BillingCycle, billingCycleFlag, 0, "")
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
	if q.Command != "activity" {
		fs.StringVar(&q.CycleGroup, quotaCycleFlag, "", "")
		fs.BoolVar(&raw.previous, previousFlag, false, "")
	}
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
	if err := validateQuotaCycle(q, raw); err != nil {
		return err
	}
	if q.Client != "" && !meter.ValidClient(q.Client) {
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

// validateQuotaCycle takes a cycle alone: it settles the account and the range.
func validateQuotaCycle(q *index.Request, raw parsedFlags) error {
	switch {
	case !raw.has(quotaCycleFlag) && !raw.has(previousFlag):
		return nil
	case !raw.has(quotaCycleFlag):
		return cliArgError{command: q.Command, reason: "--previous needs --quota-cycle"}
	case q.CycleGroup == "":
		return cliArgError{command: q.Command, reason: "--quota-cycle needs a quota_cycle_group of tokenbit windows"}
	case raw.has("account", "subscription", "include-inferred", "from", "until"):
		return cliArgError{command: q.Command, reason: "--quota-cycle sets the account and the range, and cannot combine with --account, --subscription, --include-inferred, --from or --until"}
	}
	if raw.previous {
		q.CycleBack = 1
	}
	return nil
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
	if q.BillingCycle < 0 || q.BillingCycle > index.MaxBillingCycleOffset {
		return cliArgError{command: q.Command, reason: "--billing-cycle out of range"}
	}
	if (raw.from == "") != (raw.until == "") || raw.from != "" && raw.has(billingCycleFlag) {
		return cliArgError{command: q.Command, reason: "--from and --until must be paired and cannot combine with --billing-cycle"}
	}
	if (q.GoPlan == "") != (q.GoModel == "") {
		return cliArgError{command: q.Command, reason: "--go-plan and --go-model must be paired"}
	}
	if q.GoPlan == "" {
		return nil
	}
	if q.Account == "" || q.BillingCycle > 0 || !slices.Contains(meter.GoModels(q.GoPlan), q.GoModel) || q.Subscription != "" && q.Subscription != "opencode-go" {
		return cliArgError{command: q.Command, reason: "invalid OpenCode Go parameters"}
	}
	q.Subscription = "opencode-go"
	return nil
}
