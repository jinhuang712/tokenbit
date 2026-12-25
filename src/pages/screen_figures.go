package pages

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

const (
	minutesPerHour        = 60
	weeklyWindowMinutes   = 10080
	overviewHistoryOffset = -83
	hoursPerDay           = 24
)

var (
	windowOriginLabels = map[string]words{
		"codex_log":         {"Codex 日志", "Codex log"},
		"codex_rpc":         {"Codex 查询", "asked Codex"},
		"go_usage":          {"Go 查询", "asked OpenCode Go"},
		"agy_usage":         {"agy 查询", "asked agy"},
		"claude_statusline": {"Claude 状态栏", "Claude status line"},
		"claude_history":    {"Claude 桌面历史", "Claude desktop history"},
		"local_import":      {"本地导入", "local import"},
	}
	windowPoolLabels = map[string]string{
		"gemini":     "Gemini",
		"claude-gpt": "Claude/GPT",
	}
)

func asStats(v index.Summary) stats {
	return stats{
		Attribution: v.Attribution, Attributed: v.Attributed, Unattributed: v.Unattributed,
		Token: v.Total, Input: v.Input, Cached: v.Cached, Written: v.Written, Output: v.Output,
		Requests: v.Count, Priced: v.Priced, USD: v.Estimate, Hit: v.CacheHit, Unbound: v.Unassigned,
	}
}

// NewScreen turns a report of the index into the figures of a page.
func NewScreen(sel Selection, r index.Report, now time.Time) *Screen {
	var from, until time.Time
	if r.Filter.From != nil {
		from = *r.Filter.From
	}
	if r.Filter.Until != nil {
		until = *r.Filter.Until
	}
	v := &Screen{
		Select: sel, Checked: r.Checked, From: from, Until: until, ChartFrom: r.ChartFrom, ChartTo: r.ChartTo,
		Total: asStats(r.Totals), Models: r.Models, Ledger: r.Ledger,
		Routes: r.Routes, Quota: r.Quota, Found: r.Found, Profiles: r.Sources, Now: now, Aliases: r.Aliases,
		Broken:  strings.Join(brokenSettings(r), " · "),
		Notice:  strings.Join(append(brokenSettings(r), coverageGaps(r, now)...), " · "),
		Windows: buildScreenAllowances(r),
	}
	v.Expected = r.Expected
	if pnIsOverview(sel.Page) {
		v.Models = modelUse(r.Groups)
	}
	if sel.Page == "models" {
		first, last := v.chart()
		v.ModelDays, v.SpeedDays = modelDays(r.ModelDays, first, last), r.SpeedDays
	}
	populateScreenWeek(v, r)
	if sel.ranged() {
		populateDailyChart(v, r, now)
	}
	return v
}

func brokenSettings(r index.Report) []string {
	var notices []string
	if r.QuotaError {
		notices = append(notices, Say("已忽略损坏的额度绑定", "Skipped a broken quota link"))
	}
	if r.ProfilesError {
		notices = append(notices, Say("附加目录的设置无效，已暂停读取这些目录", "The setting for extra folders is invalid, so they are not read"))
	}
	if r.SettingsError {
		notices = append(notices, Say("设置文件无效，已沿用上次的设置", "The local settings are invalid, so the last ones stay"))
	}
	return notices
}

// pnGapShare is the share of uncertain requests, one in this many, from which
// the figures of a page can be off by more than their rounding.
const pnGapShare = 100

// coverageGaps names what can still move the figures of the selected range. A
// deleted log keeps its usage, and an estimate without a cache amount carries
// a plus sign of its own.
func coverageGaps(r index.Report, now time.Time) []string {
	var notices []string
	if r.Stale {
		notices = append(notices, Say("数据已过期", "Old snapshot"))
	}
	c := r.Coverage
	if c.Pending > 0 && catchingUp(r.Sources, now) {
		notices = append(notices, Say("正在读取 ", "Catching up on ")+Amount(int64(c.Pending), "份日志", "log"))
	}
	if c.Failed > 0 {
		notices = append(notices, Amount(int64(c.Failed), "份日志无法读取", "unreadable log"))
	}
	if gaps := c.Gaps - c.Reasons["antigravity_cache_unknown"]; int64(gaps)*pnGapShare > c.Requests {
		notices = append(notices, Amount(int64(gaps), "次请求的用量无法确定", "request")+Say("", " of uncertain usage"))
	}
	return notices
}

// catchingUp tells a scan that brings new figures from the check that runs
// every few seconds and finds the last one still in order.
func catchingUp(sources []index.Source, now time.Time) bool {
	return slices.ContainsFunc(sources, func(s index.Source) bool {
		return s.Pending > 0 && now.Sub(s.LastSuccess) > time.Minute
	})
}

func buildScreenAllowances(r index.Report) []Allowance {
	records := map[string]bool{}
	var list []Allowance
	for _, w := range r.Windows {
		records[w.Subscription+"|"+w.Account] = true
		list = append(list, buildWindowAllowance(w))
	}
	return appendPendingQuotaAllowances(list, r, records)
}

func buildWindowAllowance(w meter.Window) Allowance {
	a := Allowance{
		Account: w.Account, Profile: w.Profile,
		Client: w.Client, Subscription: w.Subscription, Origin: windowOriginLabels[w.Origin].String(),
		AsOf: w.AsOf, Reset: w.Reset, Remaining: w.Remaining, Stale: w.Stale, Risk: w.Risk,
		Status: windowPeriodLabel(w), Pool: w.Pool, Minutes: w.Minutes, Length: windowLength(w),
	}
	applyWindowStatusSuffix(&a, w)
	if w.Exhaust != nil {
		a.Exhaust = *w.Exhaust
	}
	return a
}

func windowPeriodLabel(w meter.Window) string {
	label := fmt.Sprintf(Say("%d 分钟", "%d-minute"), w.Minutes)
	if w.Minutes%minutesPerHour == 0 {
		label = fmt.Sprintf(Say("%d 小时", "%d-hour"), w.Minutes/minutesPerHour)
	}
	if w.Minutes == weeklyWindowMinutes {
		label = Say("每周", "Weekly")
	}
	if w.Period == "monthly" {
		label = Say("每月", "Monthly")
	}
	if w.Origin == "agy_usage" || w.Client == "codex" && w.Pool != "codex" {
		return cmp.Or(windowPoolLabels[w.Pool], w.Pool) + " · " + label
	}
	return label + Say("窗口", " window")
}

// windowLength is a window's length as a short unit.
func windowLength(w meter.Window) string {
	const minutesPerDay = minutesPerHour * hoursPerDay
	switch {
	case w.Period == "monthly":
		return "30d"
	case w.Minutes > 0 && w.Minutes%minutesPerDay == 0:
		return fmt.Sprintf("%dd", w.Minutes/minutesPerDay)
	case w.Minutes > 0 && w.Minutes%minutesPerHour == 0:
		return fmt.Sprintf("%dh", w.Minutes/minutesPerHour)
	}
	return fmt.Sprintf("%dm", w.Minutes)
}

func applyWindowStatusSuffix(a *Allowance, w meter.Window) {
	switch {
	case w.Stale:
		a.Status += staleWindowStatusSuffix(w.Reason)
	case w.Muted:
		a.Status += Say(" · 已关闭提醒", " · muted")
	case w.Risk:
		a.Key = w.Key
	}
}

func staleWindowStatusSuffix(reason string) string {
	switch reason {
	case "window_unreported":
		return Say(" · 已停止上报", " · no longer reported")
	case "ambiguous_window":
		return Say(" · 数据冲突", " · readings disagree")
	case "awaiting_reset_observation":
		return Say(" · 等待重置后的数据", " · waiting for a reading after the reset")
	case "expired", "":
		// The last reading and its age are shown separately.
		return ""
	default:
		return " · " + quotaMessage("", reason)
	}
}

func appendPendingQuotaAllowances(list []Allowance, r index.Report, records map[string]bool) []Allowance {
	for _, state := range r.Quota {
		if !state.Enabled || records[state.Subscription+"|"+state.Account] || loginAnswered(r.Windows, state) {
			continue
		}
		list = append(list, Allowance{
			Client: state.Client, Profile: state.Profile, Subscription: state.Subscription,
			Account: state.Account, Status: quotaMessage(state.Client, state.Code),
		})
	}
	return list
}

// loginAnswered reports a query of Claude Code whose reading names the account
// of the login, which the query did not know before.
func loginAnswered(windows []meter.Window, state quota.State) bool {
	return state.Client == "claude" && state.Code == "ok" && slices.ContainsFunc(windows, func(w meter.Window) bool {
		return w.Origin == state.Origin() && w.Profile == state.Profile
	})
}

func populateScreenWeek(v *Screen, r index.Report) {
	if r.Weekly == nil {
		return
	}
	v.Weekly, v.Previous = r.Weekly, asStats(r.Weekly.Baseline)
}

func populateDailyChart(v *Screen, r index.Report, now time.Time) {
	today := index.Midnight(now)
	days := map[time.Time]point{}
	for _, g := range r.Days {
		at := index.Midnight(g.Last.Local())
		day := days[at]
		day.Total += g.Total
		day.Tools[toolKind(g.Client)] += g.Total
		days[at] = day
	}
	first, _ := v.chart()
	if from := today.AddDate(0, 0, overviewHistoryOffset); from.Before(first) {
		first = from
	}
	for at := range days {
		if at.Before(first) {
			first = at
		}
	}
	for at := first; !at.After(today); at = at.AddDate(0, 0, 1) {
		day := days[at]
		day.At = at
		v.Days = append(v.Days, day)
	}
}
