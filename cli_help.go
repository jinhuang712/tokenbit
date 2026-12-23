package main

import (
	"maps"
	"strconv"
	"strings"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

var commandDescriptions = map[string]string{
	"status":    "Source health, last successful checks and incomplete coverage.",
	"discover":  "The subscriptions that were found and why. Current configured candidates, historical routes, binding rules and windows, newest first. Routes never imply paid access.",
	"models":    "Per-model token expenditure, cache, API estimate and writing speed (tokens per second). Defaults to seven local calendar days. Accepts usage filters, --from, --until and --group-by model|route (model, provider, client and connection).",
	"economics": "Billing period, deduplicated token and API totals, reset segments, capacity estimates and payment coverage. Defaults to current local billing period. --cycle N (0=current), or --from and --until, optional --account, --subscription. Without either, subscriptions compares all of them, which needs --include-inferred when no account is confirmed, and pools come without their segments. For OpenCode Go specify --go-plan go|go-plus --go-model MODEL and --account.",
	"windows":   "Latest gauge per observed pool, with its origin and as_of. status tells what the gauge is good for: expired, a reading over 15 minutes old, though the window itself runs until resets_at; before_reset, may run out before it resets, by projected_gap_seconds; sufficient, lasts at the present pace; insufficient_samples, unverified_scope and reset_unreported, no forecast; exhausted, nothing left; ambiguous_window, logs that contradict each other.",
	"usage":     "Defaults to the latest 50 sessions. Use --group-by total for compact totals, --group-by project --sort tokens for the largest, or --session ID for the evidence of each request.",
	"activity":  "Sessions by last observed activity, not a running-state assertion.",
	"version":   "Release of this executable and the commit it was built from.",
	"report":    "Current local week to date vs same elapsed period a week earlier, or --week N (0 is current).",
}

var helpErrors = []string{"invalid_arguments", "not_indexed", "session_not_found", "index_unavailable", "invalid_preferences", "canceled"}

var help = map[string]any{
	"schema_version":  schemaVersion,
	"writes":          settingAbouts(),
	"commands":        commandDescriptions,
	"filters":         []string{"client", "provider", "model", "connection", "account", "creator", "profile", "account-basis", "session", "subscription", "project"},
	"arguments":       "--json optional (leading or trailing; JSON-only output). Run `help <command>` or `<command> --help` for per-command flags. usage, activity, models and report accept --<filter> VALUE. usage, activity, models and economics accept --from, --until (today, yesterday, a local date or RFC3339). Start inclusive, end exclusive. windows accepts --account, --client, --profile and --subscription. Account keys are distinct from creator IDs, subscription IDs and display aliases.",
	"group_by":        append([]string{"total"}, index.Groups...),
	"go_models":       meter.GoModels("go"),
	"models_group_by": []string{"model", "route"},
	"fields": map[string]string{
		"writing_speed":           "The one speed that compares every model and client: output tokens, thinking and tool calls included, over the time from the first output to the last, without the wait. Weighted over replies. output_share is how much of the output it covers, the rest has no recorded start. hourly compares averages of single hours. Null means nothing could be timed.",
		"codex_visible":           "Final answers, commentary and all visible assistant messages. Weighted TPS uses content tokens / summed message seconds. Excludes tool and separate reasoning output. A message requires a consistent turn and actual model assignment.",
		"opencode_message":        "Client-observed assistant output including reasoning. End-to-end and first-token-to-completion are separate. TTFT is in ms. Do not compare with Codex visible rate as a backend decode benchmark.",
		"timing_status":           "Coverage of observed Codex messages or OpenCode end-to-end times. Check first_token_to_completion.samples separately for TTFT coverage. index_upgrade_required means the desktop has not yet added timing tables.",
		"model_metrics":           "Token share within this filter, average tokens per measured request, and API-equivalent USD per million output tokens including input costs only if fully priced. P10, P50 and P90 are interpolated per-sample percentiles. Null speed means no valid observations.",
		"economics":               "Totals count each local request once. Pools overlap. Only bound included usage or identified Codex session proxies (includes_scoped_sessions) calibrate capacity. Proxies never assign a payer. Use the selected account and subscription to apply its billing day. With --subscription, expected_value estimates the period's whole quota at API prices from local usage between weekly readings: work done on another machine makes it too low, and lower_bound says that some quota or usage could not be valued. When the plan is recorded, basis is published_limits: the official monthly limit for the models used here, over the plan's own month, with used_fraction from the official monthly reading, which counts every machine. lower_bound with a null used_fraction means that more was used here than the estimate allows, so most of the quota went elsewhere. Without --subscription and --account, subscriptions holds the same estimate for each one over its own billing period, with recorded_spend_usd and accounts. accounts_from_readings says that requests without an account went to the one whose quota was being read then, and unnamed_api_equivalent_usd is what nothing tells apart. Add --include-inferred when no account is confirmed.",
		"segments":                "A fixed schedule and at least 10 percentage points of matched activity are needed. Estimated remaining API value assumes the same mix. It is neither a cash balance nor a promise of tokens. Check observation times and coverage.",
		"reset_inventory":         "Last reported Codex credits, optional known expiries and staleness. Potential assumes each available credit restores a full window at exhaustion, before credit expiry. No reset action is performed.",
		"ambiguous_window":        "Contradictory same-time evidence leaves used_percent and remaining_percent null and disables predictions. Disputed reset times are omitted. A measured zero is numeric.",
		"waiting_for_observation": "After a confirmed reset, segment usage still counts matched requests; final_used_percent and projected remaining capacity stay null until the next reading.",
		"quota_rejections":        "Historical Claude Code refusals. Unknown payer, no balance. Use resets_at and reset_passed. windows returns latest by profile and provider period, discover returns all indexed rejections.",
		"found_subscriptions":     "The subscriptions that the desktop lists, from what is on this computer. signs says why: recorded by the owner, an enabled quota_check, a quota_reading or usage of the last 35 days. usage alone may also come from a key that is paid by use. Finding one switches no check on. To list one that is not found, record its billing day.",
		"local_quota":             "codex_log and claude_history are local observations. Claude Desktop organization hashes are separate from Claude Code logins. local_as_of means automatic RPC was deferred for matching Codex logs.",
		"quota_refresh":           "Enabled bindings include last_attempt, last_success, next_refresh, retry_at and status. Queries never poll: the owner switches a subscription on in the configuration page of the desktop. Claude Code cannot be asked: once Claude is switched on, the desktop reads what the claude-super-statusline plugin keeps. Without that plugin, pipe the JSON of the status line script to tokenbit claude-statusline --profile PROFILE --account ACCOUNT, with the values of its entry here. Missing resets_at means no reset reported. agy-current is an unverified CLI login, Claude status lines are user-bound. Stale windows retain historical values only.",
		"account":                 "Use --group-by account, --account unknown or --account ID. Resolved at request time. creator is an unverified session hint. request_account is an explicit source identifier. See discover for profile IDs and account_aliases.",
		"attribution_coverage":    "Attributed observed tokens / all observed tokens. Null if zero tokens. ambiguous_tokens are included in unattributed_tokens. unassigned refers to subscription requests, unassigned_account_requests to accounts.",
		"account_basis":           "request_account, session_binding, creator_binding, profile_binding, creator_only, no_account_evidence or conflicting_*.",
		"session_last_context":    "Last observed request input and reported capacity. Not current occupancy. Like session_last_reported_limits it is outside the date filter.",
		"metric_state":            "Only measured/partial include observed consumption. partial: coverage names what is uncertain, unread or still to be read. Ignore counter placeholders for no_observations and not_requested.",
		"revision":                "One local transaction. CLI never collects. Compare identical filters and revision.",
		"coverage":                "What the figures may lack. uncertain_records leaves out those that are older than --from. The file counts are global. missing_files were deleted: the usage read from them before stays and does not make a result partial.",
		"totals":                  "Measured observations only. Input includes cache reads and writes. Output includes reasoning. activity_only rows are unmetered.",
		"cache_read_fraction":     "Comparable cache reads divided by comparable_input_tokens. Unknown ratios are null.",
		"api_equivalent_usd":      "Estimated subtotal of priced_observations using " + meter.Catalog + " standard rates or dated local overrides. Null means no known price. Not an invoice.",
		"payments":                "User-entered payments. Account filters only include payments explicitly tagged with the selected account. Never apportioned to models or clients.",
		"events":                  "Individual charges and activity, hashed file and record references, price/billing basis and additional source evidence.",
		"weekly":                  "Each figure of the week (now) and of the same part of the week before it (before): tokens and tokens_per_second by model, api_equivalent_usd and the highest weekly quota reading by subscription, and windows_refused, the quota windows in which Claude Code was refused. Null is unknown, not zero. Requests without a confirmed subscription count for the one that their client points to. findings name the projects that changed most. To trace a figure, repeat usage or models with --model, --client or --project over the period of filter and of previous_filter.",
		"omitted":                 "How many rows of each list --limit left out. totals still cover them. Raise --limit, or 0 for all rows. For segments, name a --subscription or an --account instead.",
		"hints":                   "Why a query found no request, and which flag would find some.",
		"day_and_hour":            "Keys of --group-by day and hour follow this machine's clock, as in the desktop.",
		"unknown":                 "Unassigned usage stays in totals. Missing, expired and zero are distinct.",
	},
	"errors": helpErrors,
}

var usageFilterFlagDocs = map[string]string{
	"project":          "Filter by project identifier.",
	"session":          "Filter by session identifier; on usage returns per-request events.",
	"provider":         "Filter by model provider identifier.",
	"client":           "Filter by known client identifier.",
	"model":            "Filter by model identifier.",
	"subscription":     "Filter by subscription identifier or unknown.",
	"connection":       "Filter by billing connection identifier.",
	"account":          "Filter by account identifier or unknown.",
	"creator":          "Filter by unverified session creator hint.",
	"profile":          "Filter by hashed client profile identifier.",
	"account-basis":    "Filter by account attribution basis.",
	"include-inferred": "With --subscription, also count requests without billing evidence whose client and connection point to it, as the desktop does. unassigned counts them. Ignored with --account.",
}

const limitFlagDoc = "Rows of each list (default 50, 0 for all). omitted counts the rows left out."

func isQueryCommand(cmd string) bool {
	_, ok := describe(cmd)
	return ok
}

func commandHelp(cmd string) (map[string]any, bool) {
	desc, ok := describe(cmd)
	if !ok {
		return nil, false
	}
	doc := map[string]any{
		"schema_version": schemaVersion,
		"read_only":      settingDocs[cmd].about == "",
		"command":        cmd,
		"description":    desc,
		"usage":          "tokenbit " + cmd + " [flags]",
		"flags":          commandFlagsDoc(cmd),
		"errors":         helpErrors,
	}
	switch cmd {
	case "usage", "activity":
		doc["group_by"] = append([]string{"total"}, index.Groups...)
	case "models":
		doc["group_by"] = []string{"model", "route"}
	case "economics":
		doc["go_models"] = meter.GoModels("go")
	}
	if setting, ok := settingDocs[cmd]; ok {
		doc["usage"] = "tokenbit " + cmd + " [" + setting.actions + "] [flags]"
	}
	return doc, true
}

func describe(cmd string) (string, bool) {
	if setting, ok := settingDocs[cmd]; ok {
		return setting.about, true
	}
	desc, ok := commandDescriptions[cmd]
	return desc, ok
}

func commandFlagsDoc(cmd string) map[string]string {
	flags := map[string]string{
		"json": "Optional JSON output flag (must be true; output is always JSON).",
	}
	maps.Copy(flags, settingDocs[cmd].flags)
	switch cmd {
	case "windows":
		flags["account"] = usageFilterFlagDocs["account"]
		flags["client"] = usageFilterFlagDocs["client"]
		flags["profile"] = usageFilterFlagDocs["profile"]
		flags["subscription"] = usageFilterFlagDocs["subscription"]
	case "economics":
		flags["account"] = usageFilterFlagDocs["account"]
		flags["subscription"] = usageFilterFlagDocs["subscription"]
		flags["include-inferred"] = usageFilterFlagDocs["include-inferred"]
		flags["cycle"] = "Billing cycle offset (0 = current, up to 120); cannot combine with --from/--until."
		flags["from"] = "Inclusive start: today, yesterday, a local date (YYYY-MM-DD) or RFC3339 timestamp; requires --until."
		flags["until"] = "Exclusive end: today, yesterday, a local date (YYYY-MM-DD) or RFC3339 timestamp; requires --from."
		flags["go-plan"] = "OpenCode Go plan (go or go-plus); requires --go-model and --account."
		flags["go-model"] = "OpenCode Go model identifier; requires --go-plan and --account."
	case "discover":
		flags["limit"] = limitFlagDoc
	case versionCommand:
		return flags
	case "report":
		maps.Copy(flags, usageFilterFlagDocs)
		flags["week"] = "Weeks back from the current one, which is 0 and runs to date: 1 is last week, up to 5200."
	case "models":
		maps.Copy(flags, usageFilterFlagDocs)
		flags["group-by"] = "Grouping key: model (default) or route."
		flags["from"] = "Inclusive start: today, yesterday, a local date (YYYY-MM-DD) or RFC3339 timestamp (millisecond precision)."
		flags["until"] = "Exclusive end: today, yesterday, a local date (YYYY-MM-DD) or RFC3339 timestamp (millisecond precision)."
	case "usage", "activity":
		maps.Copy(flags, usageFilterFlagDocs)
		flags["group-by"] = "Grouping key: total or a dimension (default: session)."
		flags["from"] = "Inclusive start: today, yesterday, a local date (YYYY-MM-DD) or RFC3339 timestamp."
		flags["until"] = "Exclusive end: today, yesterday, a local date (YYYY-MM-DD) or RFC3339 timestamp."
		flags["limit"] = limitFlagDoc
		flags["sort"] = "Order of the rows: recent (default), tokens or cost. --limit keeps the first."
	}
	return flags
}

func parseStrictBoolTrue(raw string) bool {
	v, err := strconv.ParseBool(raw)
	return err == nil && v
}

func splitFlagToken(arg string) (name, val string, hasVal bool) {
	if !strings.HasPrefix(arg, "-") {
		return "", "", false
	}
	trimmed := strings.TrimPrefix(arg, "-")
	trimmed = strings.TrimPrefix(trimmed, "-")
	if trimmed == "" {
		return "", "", false
	}
	name, val, hasVal = strings.Cut(trimmed, "=")
	return name, val, hasVal
}

func isJSONFlagArg(arg string) (isJSON, validTrue bool) {
	name, val, hasVal := splitFlagToken(arg)
	if name != "json" {
		return false, false
	}
	if !hasVal {
		return true, true
	}
	return true, parseStrictBoolTrue(val)
}

func isHelpFlagArg(arg string) (isHelp, validTrue bool) {
	name, val, hasVal := splitFlagToken(arg)
	if name != "help" && name != "h" {
		return false, false
	}
	if !hasVal {
		return true, true
	}
	return true, parseStrictBoolTrue(val)
}

type cliArgError struct {
	command string
	reason  string
}

func (e cliArgError) Error() string { return index.ErrFilter.Error() }
func (e cliArgError) Unwrap() error { return index.ErrFilter }

func (e cliArgError) diagnostic() string {
	hint := `run "tokenbit help" for usage`
	if isQueryCommand(e.command) {
		hint = `run "tokenbit ` + e.command + ` --help" for usage`
	}
	if e.reason == "" {
		return "tokenbit: invalid arguments (" + hint + ")"
	}
	return "tokenbit: invalid arguments: " + e.reason + " (" + hint + ")"
}

type strictJSONFlag struct {
	command string
	err     error
}

func (f *strictJSONFlag) String() string   { return "true" }
func (f *strictJSONFlag) IsBoolFlag() bool { return true }
func (f *strictJSONFlag) Set(raw string) error {
	if !parseStrictBoolTrue(raw) {
		f.err = cliArgError{command: f.command, reason: "--json=false is not supported"}
		return f.err
	}
	return nil
}

type strictHelpFlag struct {
	command   string
	requested bool
	err       error
}

func (f *strictHelpFlag) String() string   { return "false" }
func (f *strictHelpFlag) IsBoolFlag() bool { return true }
func (f *strictHelpFlag) Set(raw string) error {
	if !parseStrictBoolTrue(raw) {
		f.err = cliArgError{command: f.command, reason: "invalid help flag value"}
		return f.err
	}
	f.requested = true
	return nil
}

func normalizeLeadingJSON(args []string) ([]string, error) {
	if len(args) == 0 {
		return nil, cliArgError{reason: "missing command"}
	}
	if isJSON, ok := isJSONFlagArg(args[0]); isJSON {
		if !ok {
			return nil, cliArgError{reason: "--json=false is not supported"}
		}
		args = args[1:]
		if len(args) == 0 {
			return nil, cliArgError{reason: "missing command"}
		}
	}
	return args, nil
}

func resolveTopHelp(args []string) (map[string]any, bool, error) {
	if len(args) == 0 {
		return nil, false, nil
	}
	if isHelp, _ := isHelpFlagArg(args[0]); isHelp {
		return resolveLeadingHelpFlag(args[0], args[1:])
	}
	if args[0] != "help" {
		return nil, false, nil
	}
	return resolveHelpSubcommand(args[1:])
}

func resolveLeadingHelpFlag(first string, rest []string) (map[string]any, bool, error) {
	if _, valid := isHelpFlagArg(first); !valid {
		return nil, true, cliArgError{reason: "invalid help flag value"}
	}
	if len(rest) == 0 {
		return help, true, nil
	}
	if len(rest) > 1 {
		return nil, true, cliArgError{reason: "unexpected arguments after help flag"}
	}
	isJSON, ok := isJSONFlagArg(rest[0])
	if !isJSON {
		return nil, true, cliArgError{reason: "unexpected arguments after help flag"}
	}
	if !ok {
		return nil, true, cliArgError{reason: "--json=false is not supported"}
	}
	return help, true, nil
}

func resolveHelpSubcommand(rest []string) (map[string]any, bool, error) {
	var target string
	for _, arg := range rest {
		if isJSON, ok := isJSONFlagArg(arg); isJSON {
			if !ok {
				return nil, true, cliArgError{reason: "--json=false is not supported"}
			}
			continue
		}
		if target != "" {
			return nil, true, cliArgError{reason: "too many arguments for help"}
		}
		target = arg
	}
	if target == "" {
		return help, true, nil
	}
	doc, ok := commandHelp(target)
	if !ok {
		return nil, true, cliArgError{reason: "unknown command for help"}
	}
	return doc, true, nil
}
