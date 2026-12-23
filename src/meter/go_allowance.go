package meter

import (
	"maps"
	"slices"
	"time"
)

const goAllowanceSource = "https://opencode.ai/inference/go/v1/models"
const goAllowanceAsOf = "2026-12-22"

// Monthly USD of single-model usage, by Go and Go Plus, from go.monthly_usage.
var goMonthlyUSD = map[string][2]float64{
	"claude-haiku-5-5":         {15, 60},
	"deepseek-v4-pro":          {15, 60},
	"deepseek-v4.1-flash":      {100, 200},
	"deepseek-v4.1-flash-fast": {20, 80},
	"gemini-4-argon":           {15, 60},
	"gemini-decision-1":        {10, 40},
	"gemini-decision-2":        {10, 40},
	"gemini-embedding-2":       {10, 40},
	"glm-5.3":                  {200, 400},
	"glm-5.3-fast":             {20, 80},
	"glm-5.3-flash":            {60, 180},
	"glm-5.4":                  {15, 60},
	"gpt-5.6-luna":             {15, 60},
	"gpt-6-luna":               {15, 60},
	"gpt-6-luna-decision":      {10, 40},
	"grok-4.7":                 {15, 60},
	"hy4":                      {60, 240},
	"hy4-flash":                {100, 200},
	"jev-1.14":                 {10, 40},
	"jev-1.16":                 {10, 40},
	"kimi-k3":                  {15, 60},
	"kimi-k3.1-pro":            {60, 120},
	"kimi-k3.1-pro-fast":       {20, 80},
	"longcat-2.5":              {60, 240},
	"mimo-v2.6-flash":          {60, 120},
	"mimo-v2.6-pro":            {15, 60},
	"minimax-m3":               {60, 180},
	"minimax-m3.1-flash":       {20, 80},
	"minimax-m4":               {15, 60},
	"muse-ember-1.1":           {60, 240},
	"qwen3-embedding-8b":       {10, 40},
	"qwen3.7-plus":             {60, 180},
	"qwen3.8-flash":            {30, 90},
	"qwen3.8-max":              {15, 60},
	"qwen4-max":                {15, 60},
	"step-5":                   {15, 60},
	"text-embedding-3-small":   {10, 40},
}

// Allowance expresses shared Go quota in USD of subsequent usage of Model.
type Allowance struct {
	Plan           string            `json:"plan"`
	Model          string            `json:"model"`
	Source         string            `json:"source"`
	AsOf           string            `json:"as_of"`
	MonthlyUSD     float64           `json:"monthly_usd"`
	AvailableUSD   *float64          `json:"available_usd"`
	LimitingWindow string            `json:"limiting_window,omitempty"`
	Reason         string            `json:"reason,omitempty"`
	Caveat         string            `json:"caveat"`
	Windows        []AllowanceWindow `json:"windows"`
}

type AllowanceWindow struct {
	Period       string    `json:"period"`
	LimitUSD     float64   `json:"limit_usd"`
	RemainingUSD *float64  `json:"remaining_usd"`
	Reason       string    `json:"reason,omitempty"`
	AsOf         time.Time `json:"as_of,omitzero"`
}

func goAllowancePlan(plan string) int {
	switch plan {
	case "go":
		return 0
	case "go-plus":
		return 1
	default:
		return -1
	}
}

// GoModels lists the published model IDs with a finite cap for the given plan.
func GoModels(plan string) []string {
	if goAllowancePlan(plan) < 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(goMonthlyUSD))
}

func GoAllowance(plan, model string, windows []Window) *Allowance {
	return GoAllowanceAt(plan, model, windows, time.Now())
}

// GoAllowanceAt expects windows selected for one OpenCode Go account.
func GoAllowanceAt(plan, model string, windows []Window, now time.Time) *Allowance {
	p := goAllowancePlan(plan)
	monthly, ok := goMonthlyUSD[model]
	if p < 0 || !ok {
		return nil
	}
	a := &Allowance{
		Plan: plan, Model: model, Source: goAllowanceSource, AsOf: goAllowanceAsOf, MonthlyUSD: monthly[p],
		Caveat: "Estimated USD of further usage of this model, based on whole-percent readings of shared quota. Published limits can change.",
	}
	// Window fractions are specified at https://opencode.ai/docs/console/go/#usage-limits.
	a.Windows = []AllowanceWindow{
		{Period: "5h", LimitUSD: a.MonthlyUSD * .2},
		{Period: "weekly", LimitUSD: a.MonthlyUSD * .5},
		{Period: "monthly", LimitUSD: a.MonthlyUSD},
	}

	byPeriod, scopeReason := indexGoWindows(windows)
	var available *float64
	var limitingWindow string
	for i := range a.Windows {
		limit := &a.Windows[i]
		w, present := byPeriod[limit.Period]
		evaluateGoWindow(limit, w, present, scopeReason, now)
		if limit.RemainingUSD != nil && (available == nil || *limit.RemainingUSD < *available) {
			available, limitingWindow = limit.RemainingUSD, limit.Period
		}
		if a.Reason == "" {
			a.Reason = limit.Reason
		}
	}
	if a.Reason == "" {
		a.AvailableUSD, a.LimitingWindow = available, limitingWindow
	}
	return a
}

func indexGoWindows(windows []Window) (map[string]*Window, string) {
	var scopeReason string
	byPeriod := make(map[string]*Window, len(windows))
	for i, w := range windows {
		switch {
		case w.Subscription != "opencode-go" || w.Account == "" || w.Pool != windows[0].Pool:
			scopeReason = "unverified_scope"
		case w.Account != windows[0].Account && scopeReason == "":
			scopeReason = "mixed_accounts"
		}
		if _, exists := byPeriod[w.Period]; exists {
			byPeriod[w.Period] = nil
		} else {
			byPeriod[w.Period] = &windows[i]
		}
	}
	return byPeriod, scopeReason
}

func evaluateGoWindow(limit *AllowanceWindow, w *Window, present bool, scopeReason string, now time.Time) {
	if w != nil {
		limit.AsOf = w.AsOf
	}
	switch {
	case scopeReason != "":
		limit.Reason = scopeReason
	case !present:
		limit.Reason = "missing_window"
	case w == nil:
		limit.Reason = "ambiguous_window"
	case w.Stale || !w.Fresh(now):
		limit.Reason = "stale_window"
	case w.Reason == "unverified_scope" && (w.Period != "5h" || *w.Used != 0):
		limit.Reason = "ambiguous_window"
	default:
		remaining := limit.LimitUSD * ((100 - *w.Used) / 100)
		limit.RemainingUSD = &remaining
	}
}
