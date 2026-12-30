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
	monthLength           = "1mo" // of a window that lasts a month
)

var (
	windowOriginLabels = map[string]words{
		"codex_log":          {"Codex 日志", "Codex log"},
		"codex_rpc":          {"Codex 查询", "asked Codex"},
		"go_usage":           {"Go 查询", "asked OpenCode Go"},
		"agy_usage":          {"agy 查询", "asked agy"},
		"claude_statusline":  {"Claude 状态栏", "Claude status line"},
		"claude_usage_cache": {"Claude 用量缓存", "Claude usage cache"},
		"claude_sdk":         {"Claude 查询", "asked Claude"},
		"claude_history":     {"Claude 桌面历史", "Claude desktop history"},
		"local_import":       {"本地导入", "local import"},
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
	r.Catalog = r.Catalog.OrBuiltin()
	UseCatalog(r.Catalog)
	v := &Screen{
		Catalog: r.Catalog,
		Select:  sel, Checked: r.Checked, From: from, Until: until,
		Total: asStats(r.Totals), Models: r.Models, Ledger: r.Ledger,
		Routes: r.Routes, Quota: r.Quota, Found: r.Found, Profiles: r.Sources, Now: now, Aliases: r.Aliases, Settings: r.Settings,
		Broken:  strings.Join(brokenSettings(r), " · "),
		Notice:  strings.Join(append(brokenSettings(r), coverageGaps(r, now)...), " · "),
		Windows: buildScreenAllowances(r), Observations: r.Observations, QuotaOffers: r.QuotaOffers,
	}
	v.Expected, v.Cycle = r.Expected, r.Cycle
	if pnIsOverview(sel.Page) {
		v.Models = modelUse(r.Groups)
		if sel.Subscription.Any() {
			v.Hours = r.Usage
		}
	}
	populateScreenWeek(v, r)
	if sel.ranged() && !v.cycleMissing() {
		populateCharts(v, r)
		populateDays(v, r, now)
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
		a := buildWindowAllowance(w)
		a.Refill = w.LatestReset(r.Settings.Resets, w.AsOf)
		a.attachCycle(w, r.IdleCycles[w.CycleGroup], r.Settings.Resets)
		list = append(list, a)
	}
	for _, o := range r.Observations {
		records[o.Subscription+"|"+o.Account] = true
	}
	return appendPendingQuotaAllowances(list, r, records)
}

func (a *Allowance) attachCycle(w meter.Window, last *index.QuotaCycle, resets []meter.Reset) {
	if last != nil {
		a.LastCycle, a.CycleGroup = last, last.Group
		return
	}
	if !meter.ValidAccount(w.Account) || w.Origin == "claude_history" || w.Remaining == nil || a.Reset.IsZero() || !w.Fixed && *w.Remaining == fullRemaining {
		return
	}
	a.Start = w.CycleStart(resets)
	if !a.Start.After(a.AsOf) {
		a.CycleGroup = w.Group()
	}
}

func buildWindowAllowance(w meter.Window) Allowance {
	a := Allowance{
		Account: w.Account, Profile: w.Profile,
		Client: w.Client, Subscription: w.Subscription, Origin: windowOriginLabel(w),
		AsOf: w.AsOf, Reset: w.Reset, Fixed: w.Fixed, Remaining: w.Remaining, Stale: w.Stale, Risk: w.Risk,
		Status: windowPeriodLabel(w), PoolName: windowPoolName(w), Via: w.Origin, Pool: w.Pool, Minutes: w.Minutes, Length: windowLength(w), Monthly: w.Period == "monthly",
	}
	applyWindowStatusSuffix(&a, w)
	if w.Reason == "awaiting_reset_observation" {
		a.Reset = time.Time{} // of the window before the reset
	}
	if w.Exhaust != nil {
		a.Exhaust = *w.Exhaust
	}
	return a
}

// windowOriginLabel names what a reading comes from.
func windowOriginLabel(w meter.Window) string {
	if label, ok := windowOriginLabels[w.Origin]; ok {
		return label.String()
	}
	if meter.BuiltInClient(w.Client) && !external(w.Subscription) {
		return ""
	}
	return adapterOrigin(w.Client, w.Subscription)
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
	if pool := windowPoolName(w); pool != "" {
		return pool + " · " + label
	}
	return label + Say("窗口", " window")
}

// windowPoolName names the pool of a login that has more than one.
func windowPoolName(w meter.Window) string {
	if w.Origin == "agy_usage" || w.Client == "codex" && w.Pool != "codex" {
		return cmp.Or(windowPoolLabels[w.Pool], w.Pool)
	}
	return ""
}

// windowLength is a window's length as a short unit.
func windowLength(w meter.Window) string {
	const minutesPerDay = minutesPerHour * hoursPerDay
	switch {
	case w.Period == "monthly":
		return monthLength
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
		a.Note = staleWindowNote(w)
		a.Status += staleWindowStatusSuffix(w)
	case w.Muted:
		a.Note = Say("已关闭提醒", "muted")
		a.Status += " · " + a.Note
	case w.Risk:
		a.Key = w.Key
	}
}

func staleWindowStatusSuffix(w meter.Window) string {
	if note := staleWindowNote(w); note != "" {
		return " · " + note
	}
	return ""
}

func staleWindowNote(w meter.Window) string {
	switch w.Reason {
	case "window_unreported":
		return Say("已停止上报", "no longer reported")
	case "ambiguous_window":
		return Say("数据冲突", "readings disagree")
	case "awaiting_reset_observation":
		return Say("等待重置后的数据", "waiting for a reading after the reset")
	case "expired", "":
		// The last reading and its age are shown separately.
		return ""
	}
	if external(w.Subscription) {
		return adapterMessage(w.Client, w.Reason)
	}
	return quotaMessage("", w.Reason)
}

func appendPendingQuotaAllowances(list []Allowance, r index.Report, records map[string]bool) []Allowance {
	for _, state := range r.Quota {
		if !state.Enabled || records[state.Subscription+"|"+state.Account] || loginAnswered(r.Windows, state) {
			continue
		}
		list = append(list, Allowance{
			Client: state.Client, Profile: state.Profile, Subscription: state.Subscription,
			Account: state.Account, Status: stateMessage(state),
		})
	}
	return list
}

// loginAnswered reports a query of Claude Code whose reading names the account
// of the login, which the query did not know before.
func loginAnswered(windows []meter.Window, state quota.State) bool {
	return state.Asks("claude") && state.Code == "ok" && slices.ContainsFunc(windows, func(w meter.Window) bool {
		return (w.Origin == state.Origin() || w.Origin == "claude_usage_cache" || w.Origin == "claude_sdk") && w.Profile == state.Profile
	})
}

func populateScreenWeek(v *Screen, r index.Report) {
	if r.Weekly == nil {
		return
	}
	v.Weekly, v.Previous = r.Weekly, asStats(r.Weekly.Baseline)
}

// populateCharts splits the usage of the range into its hours or days.
func populateCharts(v *Screen, r index.Report) {
	if v.From.IsZero() {
		return
	}
	v.Line = newTimeline(timelineSpec{at: v.covered(), hourly: r.Hourly, running: v.Select.running(), todayChart: v.Select.todayChart(), now: pnNow(v)})
	if v.Select.Page == "models" {
		v.ModelDays, v.SpeedDays = modelDays(r.ModelDays, v.Line), r.SpeedDays
		return
	}
	v.Usage = make([]point, len(v.Line.starts))
	for i, start := range v.Line.starts {
		v.Usage[i].At = start
	}
	for _, g := range r.Usage {
		v.Usage[v.Line.find(g.Last)].add(g.Client, g.Total)
	}
}

// populateDays has every day on record up to today, whatever the range is.
func populateDays(v *Screen, r index.Report, now time.Time) {
	today := index.Midnight(now)
	days := map[time.Time]point{}
	for _, g := range r.Days {
		at := index.Midnight(g.Last.Local())
		day := days[at]
		day.add(g.Client, g.Total)
		days[at] = day
	}
	first := index.MidnightAfter(today, overviewHistoryOffset)
	for at := range days {
		if at.Before(first) {
			first = at
		}
	}
	for at := first; !at.After(today); at = index.MidnightAfter(at, 1) {
		day := days[at]
		day.At = at
		v.Days = append(v.Days, day)
	}
}
