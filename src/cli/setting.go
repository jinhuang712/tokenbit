package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// What the commands that edit Tokenbit's own settings share.

// runSetting runs a command of the form NAME [list|set|remove] [flags].
func runSetting(command string, args []string, out *json.Encoder, stderr io.Writer, run func(action string, args []string) (map[string]any, error)) int {
	action := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action, args = args[0], args[1:]
	}
	doc, err := run(action, args)
	if errors.Is(err, flag.ErrHelp) {
		return runSubcommandHelp(out, stderr, []string{command})
	}
	if err != nil {
		return handleQueryError(out, stderr, err)
	}
	return encodeJSONOutput(out, doc)
}

func parseSettingFlags(command string, args []string, bind func(*flag.FlagSet) error) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonFlag := &strictJSONFlag{command: command}
	helpFlag := &strictHelpFlag{command: command}
	fs.Var(jsonFlag, "json", "")
	fs.Var(helpFlag, "help", "")
	fs.Var(helpFlag, "h", "")
	if err := bind(fs); err != nil {
		return err
	}
	return parseCommandFlagSet(fs, args, jsonFlag, helpFlag)
}

// settings reads the settings, which also creates them for an edit.
func settings() (string, meter.Preferences, error) {
	dir, err := index.Folder()
	if err != nil {
		return "", meter.Preferences{}, err
	}
	p, err := meter.ReadPreferences(dir)
	if err != nil {
		return "", p, errors.Join(meter.ErrSettings, err)
	}
	return dir, p, nil
}
