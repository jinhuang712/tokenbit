package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// The adapter command manages the programs that read what Tokenbit does not
// know. It edits the registry and leaves the index to the app, for which it
// puts work into the inbox.

const adapterCommand = "adapter"

type adapterFlags struct {
	dir, id string
	link    bool
}

type adapterAction struct {
	argument string // what stands behind the action, or nothing
	optional bool
	run      func(ctx context.Context, argument string, raw adapterFlags) (map[string]any, error)
}

func adapterActions() map[string]adapterAction {
	return map[string]adapterAction{
		"init":    {argument: "ID", run: initAdapter},
		"check":   {argument: "DIR", run: checkAdapter},
		"add":     {argument: "DIR", run: addAdapter},
		"list":    {run: listAdapters},
		"enable":  {argument: "ID", run: enableAdapter},
		"disable": {argument: "ID", run: disableAdapter},
		"scan":    {run: scanAdapters},
		"doctor":  {argument: "ID", optional: true, run: doctorAdapters},
		"remove":  {argument: "ID", run: removeAdapter},
	}
}

func runAdapter(ctx context.Context, args []string, out *json.Encoder, stderr io.Writer) int {
	doc, err := adapterResult(ctx, args)
	if errors.Is(err, flag.ErrHelp) {
		return runSubcommandHelp(out, stderr, []string{adapterCommand})
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return handleAdapterError(out, stderr, err)
	}
	doc["schema_version"] = schemaVersion
	if code := encodeJSONOutput(out, doc); code != exitOK || doc["ok"] != false {
		return code
	}
	return exitError // the report itself says what is wrong
}

func adapterResult(ctx context.Context, args []string) (map[string]any, error) {
	name := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	action, ok := adapterActions()[name]
	if !ok {
		return nil, adapterError("use init, check, add, list, enable, disable, scan, doctor or remove")
	}
	var raw adapterFlags
	rest, err := parseWithArguments(adapterCommand, args, func(fs *flag.FlagSet) { bindAdapterFlags(fs, name, &raw) })
	if err != nil {
		return nil, err
	}
	if !action.takes(len(rest)) || slices.Contains(rest, "") {
		return nil, adapterError(strings.TrimSpace("the form is: tokenbit adapter " + name + " " + action.argument))
	}
	argument := strings.Join(rest, "")
	id := raw.id
	if action.argument == "ID" {
		id = argument
	}
	if id != "" && !meter.ValidExtSegment(id) {
		return nil, adapterError("an adapter ID takes up to 32 of a-z, 0-9, _ and -")
	}
	return action.run(ctx, argument, raw)
}

func (a adapterAction) takes(arguments int) bool {
	if a.argument == "" {
		return arguments == 0
	}
	return arguments == 1 || arguments == 0 && a.optional
}

func bindAdapterFlags(fs *flag.FlagSet, action string, raw *adapterFlags) {
	switch action {
	case "init":
		fs.Func("dir", "", filled(&raw.dir))
	case "add":
		fs.BoolVar(&raw.link, "link", false, "")
	case "scan":
		fs.Func("adapter", "", filled(&raw.id))
	}
}

// filled takes a value that is not empty. An empty one is most often a variable
// that a script forgot to set, and would mean all adapters or this folder.
func filled(into *string) func(string) error {
	return func(value string) error {
		if value == "" {
			return errors.New("empty")
		}
		*into = value
		return nil
	}
}

// parseWithArguments parses flags with arguments before, between or behind them.
func parseWithArguments(command string, args []string, bind func(*flag.FlagSet)) ([]string, error) {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonFlag, helpFlag := &strictJSONFlag{command: command}, &strictHelpFlag{command: command}
	fs.Var(jsonFlag, "json", "")
	fs.Var(helpFlag, "help", "")
	fs.Var(helpFlag, "h", "")
	bind(fs)
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, firstError(jsonFlag.err, helpFlag.err, cliArgError{command: command, reason: flagReason(fs, err)})
		}
		if fs.NArg() == 0 {
			break
		}
		rest, args = append(rest, fs.Arg(0)), fs.Args()[1:]
	}
	if helpFlag.requested {
		return nil, flag.ErrHelp
	}
	return rest, nil
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func adapterError(reason string) error { return cliArgError{command: adapterCommand, reason: reason} }

func initAdapter(_ context.Context, id string, raw adapterFlags) (map[string]any, error) {
	dir := raw.dir
	if dir == "" {
		dir = id
	}
	files, err := adapter.Scaffold(dir, id)
	if err != nil {
		return nil, err
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return map[string]any{
		"adapter": id, "dir": dir, "files": files,
		"next": []string{"go build -o bin/adapter . (on Windows bin/adapter.exe), in that folder", "tokenbit adapter check DIR", "tokenbit adapter add DIR", "tokenbit adapter enable " + id},
	}, nil
}

func checkAdapter(ctx context.Context, dir string, _ adapterFlags) (map[string]any, error) {
	r := adapter.Check(ctx, dir)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return map[string]any{"ok": r.OK, "report": r}, nil
}

// adapterRow shows an entry of the registry with what the owner approves by
// enabling it.
type adapterRow struct {
	ID           string                `json:"id"`
	Version      string                `json:"version"`
	Name         meter.LocalizedText   `json:"name"`
	Enabled      bool                  `json:"enabled"`
	Linked       bool                  `json:"linked"`
	Dir          string                `json:"dir"`
	Capabilities []string              `json:"capabilities"`
	ReadScopes   []adapter.ReadScope   `json:"read_scopes,omitempty"`
	EnvAllow     []string              `json:"env_allow,omitempty"`
	Network      adapter.NetworkPolicy `json:"network,omitzero"`
	BinarySHA256 string                `json:"binary_sha256"`
	AddedAt      time.Time             `json:"added_at"`
	EnabledAt    time.Time             `json:"enabled_at,omitzero"`
}

func rowOf(reg adapter.RegisteredAdapter) adapterRow {
	return adapterRow{
		ID: reg.ID, Version: reg.Version, Name: reg.Manifest.Name, Enabled: reg.Enabled, Linked: reg.Linked, Dir: reg.Dir,
		Capabilities: reg.Capabilities, ReadScopes: reg.ReadScopes, EnvAllow: reg.EnvAllow, Network: reg.Network,
		BinarySHA256: reg.BinarySHA256, AddedAt: reg.AddedAt, EnabledAt: reg.EnabledAt,
	}
}

func addAdapter(_ context.Context, dir string, raw adapterFlags) (map[string]any, error) {
	return withDataDir(func(dataDir string) (map[string]any, error) {
		at := adapter.Copied
		if raw.link {
			at = adapter.Linked
		}
		reg, err := adapter.AddAdapter(dataDir, dir, at)
		return map[string]any{"adapter": rowOf(reg), "next": "tokenbit adapter enable " + reg.ID}, err
	})
}

func withDataDir(run func(dataDir string) (map[string]any, error)) (map[string]any, error) {
	dataDir, err := index.Folder()
	if err != nil {
		return nil, err
	}
	doc, err := run(dataDir)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func listAdapters(context.Context, string, adapterFlags) (map[string]any, error) {
	return withDataDir(func(dataDir string) (map[string]any, error) {
		all, err := adapter.LoadRegistry(dataDir)
		rows := make([]adapterRow, 0, len(all.Adapters))
		for _, reg := range all.Adapters {
			rows = append(rows, rowOf(reg))
		}
		return map[string]any{"adapters": rows, "damaged": orEmpty(all.Broken), "isolation": adapter.SystemIsolation()}, err
	})
}

func enableAdapter(_ context.Context, id string, _ adapterFlags) (map[string]any, error) {
	return withDataDir(func(dataDir string) (map[string]any, error) {
		reg, err := adapter.EnableAdapter(dataDir, id)
		return map[string]any{"adapter": rowOf(reg), "isolation": adapter.SystemIsolation(), "online_quota_checks": false}, err
	})
}

func disableAdapter(_ context.Context, id string, _ adapterFlags) (map[string]any, error) {
	return withDataDir(func(dataDir string) (map[string]any, error) {
		reg, err := adapter.DisableAdapter(dataDir, id)
		return map[string]any{"adapter": rowOf(reg)}, err
	})
}

func removeAdapter(_ context.Context, id string, _ adapterFlags) (map[string]any, error) {
	return withDataDir(func(dataDir string) (map[string]any, error) {
		reg, err := adapter.RemoveAdapter(dataDir, id)
		return map[string]any{"removed": reg.ID, "deleted_copy": !reg.Linked, "kept": "usage, names, settings and bindings stay"}, err
	})
}

var errAdapterOff = errors.New("adapter_disabled")

func enabledAdapter(dataDir, id string) (adapter.RegisteredAdapter, error) {
	reg, err := adapter.FindAdapter(dataDir, id)
	if err == nil && !reg.Enabled {
		err = errAdapterOff
	}
	return reg, err
}

// orEmpty keeps an empty list from reading as null, which means unknown.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// adapterReasons say what to do about a failure. Its own text names a line or a
// part, and never a value.
var adapterReasons = map[string]string{
	"adapter_disabled":                "the adapter is off (tokenbit adapter enable ID)",
	adapter.ErrUnknownAdapter.Error(): "no such adapter (tokenbit adapter list)",
	adapter.ErrDigestMismatch.Error(): "the program or the manifest changed since it was added; look at the change, then add and enable it again",
	adapter.ErrBinary.Error():         "the program of the entrypoint is missing, not executable or a link; build it first",
	adapter.ErrRegistry.Error():       "adapters.json in the data folder is damaged; a single entry that is can be removed (tokenbit adapter remove ID)",
	adapter.ErrRegistryBusy.Error():   "another command or the app is using the adapters; try again",
	adapter.ErrRegistryWrite.Error():  "the data folder cannot be written",
	adapter.ErrInboxFull.Error():      "too much work is waiting; open Tokenbit desktop, which takes it",
	adapter.ErrOutputLimit.Error():    "too much at once; hand it over in parts of at most 16 MB",
	adapter.ErrUnsupported.Error():    "the manifest does not have the capability usage",
	"index_unavailable":               "the data folder is unavailable",
}

func handleAdapterError(out *json.Encoder, stderr io.Writer, err error) int {
	if errors.Is(err, context.Canceled) || errors.Is(err, index.ErrFilter) {
		return handleQueryError(out, stderr, err)
	}
	code := adapter.ErrorCode(err)
	switch {
	case errors.Is(err, errAdapterOff):
		code = errAdapterOff.Error()
	case code == adapter.ErrAdapterFailed.Error():
		code = "index_unavailable"
	}
	reason, known := adapterReasons[code]
	if !known {
		reason = err.Error()
	}
	return encodeQueryError(out, stderr, code, "tokenbit: "+reason, exitError)
}
