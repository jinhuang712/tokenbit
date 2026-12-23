package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"runtime/debug"
)

// appVersion is the version in mygo.json, which the packages carry. A test
// keeps them equal.
const appVersion = "0.1.1"

const versionCommand = "version"

func runVersion(args []string, out *json.Encoder, stderr io.Writer) int {
	err := parseSettingFlags(versionCommand, args, func(*flag.FlagSet) error { return nil })
	if errors.Is(err, flag.ErrHelp) {
		return runSubcommandHelp(out, stderr, []string{versionCommand})
	}
	if err != nil {
		return handleQueryError(out, stderr, err)
	}
	return encodeJSONOutput(out, versionDoc())
}

// versionDoc names the release and the commit that it was built from, since
// builds of one release differ.
func versionDoc() map[string]any {
	doc := map[string]any{"schema_version": schemaVersion, "version": appVersion}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return doc
	}
	for _, one := range info.Settings {
		switch one.Key {
		case "vcs.revision":
			doc["commit"] = one.Value
		case "vcs.time":
			doc["committed_at"] = one.Value
		case "vcs.modified":
			doc["uncommitted_changes"] = one.Value == "true"
		}
	}
	return doc
}
