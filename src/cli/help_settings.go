package cli

// What a command that edits Tokenbit's own settings does. None of them touches
// the files of another tool.
type settingDoc struct {
	about, actions string
	flags          map[string]string
	forms          []string // of a command that takes more than flags
	errors         []string // that only this command has
}

const (
	setActions = "list|set|remove"
	addActions = "list|add|remove"

	atFlagDoc      = "When it happened: today, yesterday, a local date or RFC3339. Required."
	accountFlagDoc = "Account key as in discover. Without it, the record is for the whole subscription."
	scopeFlagDoc   = "As in the routes of discover. Required."
)

var settingDocs = map[string]settingDoc{
	priceCommand: {
		about:   "Local rates behind every API estimate, in USD per million tokens. The desktop then prices the ledger again; until it has run, queries keep the old estimate.",
		actions: setActions,
		flags: map[string]string{
			"model":          "Exact model identifier as logged. Required by set and remove. Names are never matched by a part.",
			"provider":       "The provider as in the routes of discover. set: the price serves only requests that it answered, and goes before one without a provider. remove: only the prices of this provider; without it, only those that name none. list shows it as provider.",
			"input":          "set: price of uncached input. Required.",
			"output":         "set: price of output, reasoning included. Required.",
			"cache-read":     "set: price of cached input. Without it, requests with cache reads stay without an estimate.",
			"cache-write":    "set: price of a five-minute cache write.",
			"cache-write-1h": "set: price of a one-hour cache write.",
			"above-input":    "set: the price serves only requests with more input tokens than this, cache included. It then covers the whole request.",
			"from":           "set: inclusive start (RFC3339, or YYYY-MM-DD in UTC), required. remove: only the price that starts here.",
			"until":          "set: exclusive end. Without it the price runs to the next recorded change.",
		},
	},
	planCommand: {
		about:   "The plan that a subscription is on, which no service reports. Only OpenCode Go publishes limits in USD, so only its plan is kept. economics --subscription opencode-go then values the current billing cycle by those limits, or the quota month of the plan when there is an official monthly reading.",
		actions: setActions,
		flags: map[string]string{
			"subscription": "Required by set and remove. Only opencode-go has plans.",
			"plan":         "set: go or go-plus.",
		},
	},
	paymentCommand: {
		about:   "What the owner paid for a subscription. economics divides the estimate by it. Record only what the owner told you.",
		actions: addActions,
		flags: map[string]string{
			"subscription": "claude, chatgpt, google-ai-ultra, opencode-go or another label. Required.",
			"account":      accountFlagDoc,
			"at":           atFlagDoc,
			"usd":          "add: amount in dollars. Required.",
			"kind":         "subscription (default) or extra. remove: only needed when both kinds match.",
		},
	},
	billingCommand: {
		about:   "The day of the month on which a subscription is billed. Without one, a billing cycle is a calendar month.",
		actions: setActions,
		flags: map[string]string{
			"subscription": "Required by set and remove. default is for every subscription without a day of its own.",
			"account":      accountFlagDoc,
			"day":          "set: 1 to 31. A shorter month ends on its last day.",
		},
	},
	resetCommand: {
		about:   "Resets of a quota window that have already happened and that the readings cannot tell from their schedule. Recording one changes nothing at the provider.",
		actions: addActions,
		flags: map[string]string{
			"subscription":   "As in windows. Required.",
			"account":        "As in windows. Required.",
			"pool":           "As in windows. Required.",
			"window-minutes": "As in windows: 300 for five hours, 10080 for a week. Required.",
			"at":             atFlagDoc,
			"before":         "add: used percent before the reset. Required.",
			"after":          "add: used percent after it (default 0).",
			"kind":           "add: manual (default), paid, partial or refill.",
			"usd":            "add: what it cost. One reset that moves several windows is recorded at the same instant for each, with the cost on one of them.",
		},
	},
	aliasCommand: {
		about:   "The name that the desktop shows for an account. It never changes who pays.",
		actions: setActions,
		flags: map[string]string{
			"account": "Account key as in discover. Required by set and remove.",
			"name":    "set: a short label. Never an e-mail address or a key.",
		},
	},
	bindingCommand: {
		about:   "Who pays for the requests of a route, over an interval. The logs often do not say; record only what the owner confirmed. set cuts an older rule for the same route at its bounds, and an open end stops at the next rule. The desktop then attributes the ledger again.",
		actions: setActions,
		flags: map[string]string{
			"client":          scopeFlagDoc,
			"connection":      scopeFlagDoc,
			"profile":         "As in the routes of discover. Needed to name an account.",
			"creator":         "As in the routes of discover (default unknown, for a route without one).",
			"session":         "Only this session.",
			"request-account": "The account that the requests name themselves. Only the subscription can then be set.",
			"account":         "set: account key of the payer.",
			"subscription":    "set: required.",
			"kind":            "set: included (default), extra, free or unknown.",
			"from":            "Inclusive start: today, yesterday, a local date or RFC3339. Required. remove: the start of the rule.",
			"until":           "set: exclusive end.",
		},
	},
	profileCommand: {
		about:   "Folders of logs besides the usual ones. Removing one keeps what was read from it.",
		actions: addActions,
		flags: map[string]string{
			"client": "codex, claude, antigravity, antigravity-cli, gemini or opencode. Required by add and remove.",
			"name":   "Required by add and remove.",
			"path":   "add: absolute path of an existing folder that no other source covers.",
		},
	},
	adapterCommand: {
		about: "Programs that read the usage of tools which Tokenbit does not know. Each speaks protocol 1: one JSON request on standard input, one JSON object per line back. " +
			"add pins the bytes of its manifest and its program and runs nothing. enable lets the app scan (discover) and read (usage, quota.local) with it, offline, from then on; it never turns an online quota check (quota.active) on. " +
			"Only the owner does, with the switch of the subscription in the desktop, for the adapter as it is: disabling, removing or changing it ends the check at once, and enabling it again does not bring the check back. Another login ends it as well, as account_changed. " +
			"A program that changed is refused as digest_mismatch until it is added again. isolation says what this system enforces: macOS keeps a run from writing files, from having another app, launchd or a program behind a Unix socket act for it and, offline, from the network; " +
			"on macOS and Linux its process group ends with it, which a child leaves by setsid; Windows ends all of its processes, and does not keep it from writing files or going online. " +
			"read_scopes and network.hosts are declared by the adapter for the owner to judge. No system enforces them: an online quota check that the owner allowed can reach any host. Add only what the owner trusts.",
		actions: "init|check|add|list|enable|disable|scan|doctor|remove",
		forms: []string{
			"tokenbit adapter init ID [--dir DIR]: a starter in Go that can be built as it is",
			"tokenbit adapter check DIR: runs discover, the beginning of usage and quota.local offline, and says what breaks the protocol; exit code 1 when something does",
			"tokenbit adapter add DIR [--link]: registers a copy, or the folder itself if no other user can write to it; one with the same ID gives way, and has to be enabled again",
			"tokenbit adapter list",
			"tokenbit adapter enable ID, tokenbit adapter disable ID",
			"tokenbit adapter scan [--adapter ID]: looks right now and has the app do the same",
			"tokenbit adapter doctor [ID]: digest, last scan and sync, last offline quota reading (local_quota), errors and cursors, without running anything",
			"tokenbit adapter remove ID: also one whose entry is damaged; its usage, names and bindings stay",
		},
		flags: map[string]string{
			"dir":     "init: the folder to write to (default: one named after the ID, here).",
			"link":    "add: pin the folder where it is instead of a copy, for work on an adapter.",
			"adapter": "scan: only this adapter.",
		},
		errors: []string{
			"adapter_disabled", "unknown_adapter", "digest_mismatch", "invalid_manifest", "invalid_bundle", "adapter_binary_unavailable", "scaffold_failed",
			"invalid_adapter_registry", "adapter_registry_busy", "adapter_registry_write_failed", "adapter_inbox_full",
			"adapter_start_failed", "adapter_failed", "adapter_timeout", "adapter_output_limit", "invalid_protocol", "invalid_result", "invalid_cursor",
		},
	},
	ingestCommand: {
		about: "Hands usage over that no adapter has to fetch: the lines of a usage answer of protocol 1 on standard input, for an adapter that is enabled. Each line names its client, and its profile unless that is default. " +
			"The last one is {\"type\":\"done\",\"mode\":\"incremental\",\"complete\":true}. One wrong line refuses all of them. Paths, sessions and accounts are kept as digests alone. The app takes it from the inbox as soon as it runs. It adds to what was handed over before, and a request with the same id replaces itself.",
		forms: []string{"tokenbit ingest --adapter ID < usage.ndjson"},
		flags: map[string]string{
			"adapter": "The ID of an adapter that is enabled and has the capability usage. Required.",
		},
		errors: []string{"adapter_disabled", "unknown_adapter", "invalid_protocol", "invalid_result", "unsupported_operation", "adapter_output_limit", "adapter_inbox_full"},
	},
}

func settingAbouts() map[string]string {
	out := make(map[string]string, len(settingDocs))
	for name, doc := range settingDocs {
		out[name] = doc.about
	}
	return out
}
