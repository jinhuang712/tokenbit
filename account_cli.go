package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"time"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

// Who pays for the requests of a client, and how an account is called.

const (
	aliasCommand   = "alias"
	bindingCommand = "binding"
	profileCommand = "profile"
)

// ---- names of accounts ----

func runAlias(args []string, out *json.Encoder, stderr io.Writer) int {
	return runSetting(aliasCommand, args, out, stderr, aliasResult)
}

func aliasResult(action string, args []string) (map[string]any, error) {
	var account, name string
	err := parseSettingFlags(aliasCommand, args, func(fs *flag.FlagSet) error {
		switch action {
		case "set":
			fs.StringVar(&name, "name", "", "")
		case "remove":
		case "list":
			return nil
		default:
			return aliasError("use list, set or remove")
		}
		fs.StringVar(&account, "account", "", "")
		return nil
	})
	if err != nil {
		return nil, err
	}
	dir, p, err := settings()
	if err != nil {
		return nil, err
	}
	switch {
	case action == "list":
		return listed("account_aliases", aliases(p))
	case !meter.ValidAccount(account):
		return nil, aliasError("--account is an account key from tokenbit discover")
	case action == "set" && !meter.ValidAlias(name):
		return nil, aliasError("--name is a short label, not an e-mail address or a key")
	case action == "remove" && p.Aliases[account] == "":
		return nil, aliasError("this account has no name")
	}
	return changed(dir, p, aliases, func() error { return meter.RenameAccount(dir, account, name) })
}

func aliasError(reason string) error { return cliArgError{command: aliasCommand, reason: reason} }

func aliases(p meter.Preferences) map[string]string { return known(p.Aliases) }

// ---- who pays ----

func runBinding(args []string, out *json.Encoder, stderr io.Writer) int {
	return runSetting(bindingCommand, args, out, stderr, bindingResult)
}

type bindingFlags struct {
	meter.Binding
	from, until string
}

func bindBindingFlags(fs *flag.FlagSet, action string, raw *bindingFlags) error {
	switch action {
	case "list":
		return nil
	case "set":
		fs.StringVar(&raw.until, "until", "", "")
		fs.StringVar(&raw.Target, "account", "", "")
		fs.StringVar(&raw.Subscription, "subscription", "", "")
		fs.StringVar(&raw.Kind, "kind", "included", "")
	case "remove":
	default:
		return bindingError("use list, set or remove")
	}
	fs.StringVar(&raw.from, "from", "", "")
	fs.StringVar(&raw.Client, "client", "", "")
	fs.StringVar(&raw.Connection, "connection", "", "")
	fs.StringVar(&raw.Profile, "profile", "", "")
	fs.StringVar(&raw.Creator, "creator", meter.Unknown, "")
	fs.StringVar(&raw.Session, "session", "", "")
	fs.StringVar(&raw.RequestAccount, "request-account", "", "")
	return nil
}

func bindingResult(action string, args []string) (map[string]any, error) {
	var raw bindingFlags
	if err := parseSettingFlags(bindingCommand, args, func(fs *flag.FlagSet) error { return bindBindingFlags(fs, action, &raw) }); err != nil {
		return nil, err
	}
	dir, p, err := settings()
	if err != nil {
		return nil, err
	}
	if action == "list" {
		return listed("bindings", bindings(p))
	}
	b, err := raw.rule()
	if err != nil {
		return nil, err
	}
	if action == "remove" {
		if b, err = only(bindingCommand, p.Bindings, func(v meter.Binding) bool { return v.SameScope(b) && v.From.Equal(b.From) }); err != nil {
			return nil, err
		}
		return changed(dir, p, bindings, func() error { return meter.RemoveBinding(dir, b) })
	}
	if !b.Valid() {
		return nil, bindingError("--subscription and --account are required, with --client, --connection and --profile as in tokenbit discover")
	}
	return changed(dir, p, bindings, func() error { return meter.SetBinding(dir, b) })
}

func bindingError(reason string) error { return cliArgError{command: bindingCommand, reason: reason} }

func bindings(p meter.Preferences) []meter.Binding {
	if p.Bindings == nil {
		return []meter.Binding{}
	}
	return p.Bindings
}

func (raw bindingFlags) rule() (meter.Binding, error) {
	b := raw.Binding
	if b.Client == "" || b.Connection == "" || raw.from == "" {
		return b, bindingError("--client, --connection and --from are required")
	}
	now := time.Now().Local()
	from, err := parseTimeBound(raw.from, bindingCommand, now)
	if err != nil {
		return b, err
	}
	until, err := parseTimeBound(raw.until, bindingCommand, now)
	if err != nil {
		return b, err
	}
	b.From = *from
	if until != nil {
		if !until.After(*from) {
			return b, bindingError("--from must precede --until")
		}
		b.Until = *until
	}
	return b, nil
}

// ---- where a client keeps more logs ----

func runProfile(args []string, out *json.Encoder, stderr io.Writer) int {
	return runSetting(profileCommand, args, out, stderr, profileResult)
}

func profileResult(action string, args []string) (map[string]any, error) {
	var v index.ExtraProfile
	err := parseSettingFlags(profileCommand, args, func(fs *flag.FlagSet) error {
		switch action {
		case "add":
			fs.StringVar(&v.Path, "path", "", "")
		case "remove":
		case "list":
			return nil
		default:
			return profileError("use list, add or remove")
		}
		fs.StringVar(&v.Client, "client", "", "")
		fs.StringVar(&v.Name, "name", "", "")
		return nil
	})
	if err != nil {
		return nil, err
	}
	dir, err := dataDir()
	if err != nil {
		return nil, err
	}
	before, err := index.ExtraProfiles(dir)
	if err != nil {
		return nil, errors.Join(meter.ErrSettings, err)
	}
	switch action {
	case "add":
		err = addProfile(dir, v)
	case "remove":
		if err = index.RemoveProfile(dir, v.Client, v.Name); err != nil {
			err = profileError("no added folder of this client has this name (tokenbit profile list shows them)")
		}
	default:
		return listed("profiles", before)
	}
	if err != nil {
		return nil, err
	}
	after, err := index.ExtraProfiles(dir)
	if err != nil {
		return nil, errors.Join(meter.ErrSettings, err)
	}
	return map[string]any{"schema_version": schemaVersion, "before": before, "after": after}, nil
}

func addProfile(dir string, v index.ExtraProfile) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if index.AddProfile(dir, index.Roots(home), v.Client, v.Name, v.Path) != nil {
		return profileError("--client, a new --name and an existing absolute --path are required, and the folder may not overlap one that is read already")
	}
	return nil
}

func profileError(reason string) error { return cliArgError{command: profileCommand, reason: reason} }
