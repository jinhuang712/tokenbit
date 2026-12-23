package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// The plan command records which plan a subscription is on, which only the
// owner knows. The published limits of the plan then value its quota.

const planCommand = "plan"

type planFlags struct{ subscription, plan string }

func runPlan(args []string, out *json.Encoder, stderr io.Writer) int {
	return runSetting(planCommand, args, out, stderr, planResult)
}

func planResult(action string, args []string) (map[string]any, error) {
	var raw planFlags
	if err := parseSettingFlags(planCommand, args, func(fs *flag.FlagSet) error { return bindPlanFlags(fs, action, &raw) }); err != nil {
		return nil, err
	}
	dir, p, err := settings()
	if err != nil {
		return nil, err
	}
	switch {
	case action == "list":
		return map[string]any{"schema_version": schemaVersion, "plans": known(p.Plans)}, nil
	case action == "set" && !meter.ValidPlan(raw.subscription, raw.plan):
		return nil, planError("--subscription opencode-go and --plan go or go-plus are required")
	case action == "remove" && raw.subscription == "":
		return nil, planError("--subscription is required")
	}
	before, after, err := meter.SetPlan(dir, raw.subscription, raw.plan)
	if err != nil {
		return nil, errors.Join(meter.ErrSettings, err)
	}
	return map[string]any{"schema_version": schemaVersion, "before": known(before), "after": known(after)}, nil
}

// known keeps an empty set of plans from reading as null.
func known(plans map[string]string) map[string]string {
	if plans == nil {
		return map[string]string{}
	}
	return plans
}

func bindPlanFlags(fs *flag.FlagSet, action string, raw *planFlags) error {
	switch action {
	case "list":
	case "set":
		fs.StringVar(&raw.plan, "plan", "", "")
		fs.StringVar(&raw.subscription, "subscription", "", "")
	case "remove":
		fs.StringVar(&raw.subscription, "subscription", "", "")
	default:
		return planError("use list, set or remove")
	}
	return nil
}

func planError(reason string) error { return cliArgError{command: planCommand, reason: reason} }
