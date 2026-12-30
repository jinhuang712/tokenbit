package pages

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	pnSideWidth   = 212
	pnNavHeight   = 36
	pnNavPad      = 10
	pnNavText     = 14
	pnNavIcon     = 17
	pnNavGap      = 12
	pnSubTailGap  = 8
	pnSubAside    = .72 // of the orange logo beside the picked subscriptions
	pnSpotSide    = 6
	pnSideSection = 22 // above the head of the subscriptions
	pnSubHeadTall = 20
	pnSubHeadGap  = 4
	pnSubHeadText = 12
	pnSubCountGap = 6
	pnLiftPad     = 6 // beside the word that lifts the filter
	pnSubGap      = 2 // keeps two picked rows apart
	pnSubBox      = 9 // the square before a subscription, filled while it filters
	pnSubLead     = 9 // from it to the logo
	pnSubLogoGap  = 10
	pnRuleStart   = 96  // a margin of the page from which a line parts it from the sidebar
	pnRuleFull    = 224 // and one at which the line is as strong as it gets
	pnRuleAlpha   = 0.45
)

// pnSidebar lists the pages, then the subscriptions that filter them, with
// the configuration at its foot.
func pnSidebar(v *Screen, nav func(Selection)) {
	sel := v.at()
	pnTime.note(sel)
	open := func(page string) func() {
		return func() {
			to := pnTime.kept.page(sel, page)
			if page == "" {
				to = v.resolvePlan(to)
				if to.Account != "" && !pnTime.kept.picked {
					to.timeRange = v.planRange(AccountKey{to.Subscription.One(), to.Account}, sel)
				}
			}
			nav(to)
		}
	}
	pnHandle(ui.Column()).Style(s.Width(pnSideWidth), s.Shrink(0), s.Height(s.Fill), s.Padding(0, 12, 16, 12)).Children(func() {
		pnButtonRoom()
		pnBrand()
		pnNav("overview", navName{Say("总览", "Overview"), pnIsOverview(sel.Page) && sel.Account == ""}, open(""))
		pnNav("model", navName{Say("模型分析", "Models"), sel.Page == "models"}, open("models"))
		pnNav("book", navName{Say("订阅账本", "Plan value"), sel.Page == "economics"}, open("economics"))
		pnNav("report", navName{Say("报告", "Report"), sel.Page == "report"}, open("report"))
		if subs := pnSubs(v); len(subs) > 0 {
			pnPlanList(v, subs, sel, nav)
		}
		ui.Spacer()
		pnConfigNav(v, sel, open("config"))
		pnSideRule()
	})
}

// pnSideRule is the line at the end of the sidebar in a wide window, where the
// page stands far from it.
func pnSideRule() {
	size := ui.Current().Size()
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Width(1), s.Dynamic(func() s.Attr {
		return s.Background(pnRule.Alpha(pnRuleStrength(size.Get().Width)))
	}))
}

// pnRuleStrength is how much of that line shows in a window that wide. It goes
// by the widest page on all of them, so that the line stays as the pages turn.
func pnRuleStrength(window float32) float32 {
	const way = pnRuleFull - pnRuleStart
	return pnRuleAlpha * min(max((pnGutter(window, pnPageMax)-pnRuleStart)/way, 0), 1)
}

// pnBrand is the name of the app, in line with the icons below it, and the
// button that refreshes, in line with the end of the rows. The logo hops when
// it is clicked, which is no use to the keyboard.
func pnBrand() {
	ui.Row().Style(s.Align(s.Center), s.Height(Band), s.Shrink(0), s.Margin(0, 0, 8, pnNavPad)).Children(func() {
		ui.Row().OnClick(pnSide.wave).Style(s.Align(s.Center), s.Gap(10), pnNoHandle).Children(func() {
			pnMark()
			pnBold("Tokenbit", 18, pnInk, true)
		})
		ui.Spacer()
		pnRefresh()
	})
}

// navName is the name of a sidebar row, brighter while the row is on.
type navName struct {
	text string
	on   bool
}

func (n navName) ink() s.Color {
	if n.on {
		return pnInk
	}
	return pnSub
}

func (n navName) draw() ui.Element {
	if n.on {
		return pnBold(n.text, pnNavText, pnInk, false)
	}
	return pnText(n.text, pnNavText, pnSub)
}

// pnConfigNav leads to the configuration page. A small mark tells that there
// are new subscriptions, until the page has shown them.
func pnConfigNav(v *Screen, sel Selection, open func()) {
	name := navName{Say("配置", "Settings"), sel.Page == "config"}
	pnNav("settings", name, open, func() {
		if n := len(v.Fresh); n > 0 && !name.on {
			ui.Spacer()
			pnSpot(pnSwitchOn, Say("发现 ", "Found ")+Amount(int64(n), "个新订阅", "plan")+Say("，尚未开启额度查询", " without a quota check"))
		}
	})
}

// pnSpot is the small square that points at a row.
func pnSpot(ink s.Color, why string) ui.Element {
	return ui.Box().Style(s.Width(pnSpotSide), s.Height(pnSpotSide), s.Shrink(0), s.Radius(1), s.Background(ink)).Label(why).Tooltip(why)
}

func pnNav(icon string, name navName, tap func(), after ...func()) {
	tint := pnIcon
	if name.on {
		tint = pnInk
	}
	row := pnNavRow(tap, func() {
		glyph(icon, pnNavIcon, tint)
		name.draw()
		for _, draw := range after {
			draw()
		}
	})
	if name.on {
		row.Current(ui.CurrentPage)
	}
}

func pnNavRow(tap, body func()) ui.Element {
	return pnTap(ui.Row(), tap).Style(s.Width(s.Fill), s.Height(pnNavHeight), s.Padding(0, pnNavPad), s.Gap(pnNavGap), s.Align(s.Center), s.Radius(pnRadius), pnTouch(pnCard), pnNoHandle).Children(body)
}

// pnSubHead tells that the list below filters the pages. Once some are picked, it
// counts them and ends in what lifts them all.
func pnSubHead(sel Selection, nav func(Selection)) {
	ui.Row().Style(s.Width(s.Fill), s.Height(pnSubHeadTall), s.Shrink(0), s.Margin(pnSideSection, 0, pnSubHeadGap, 0), s.Padding(0, pnNavPad-pnLiftPad, 0, pnNavPad), s.Align(s.Center)).Children(func() {
		pnText(Say("按订阅筛选", "Filter by plan"), pnSubHeadText, pnMute).Style(s.NoWrap(true))
		picked := sel.Subscription.Count()
		if picked == 0 {
			pnFocus.skip()
			return
		}
		count := fmt.Sprintf(Say("已选 %d 个", "%d selected"), picked)
		pnText(fmt.Sprint(picked), pnSubHeadText, pnInk).Style(s.Margin(0, 0, 0, pnSubCountGap), s.FontFeatures(pnDigits)).Label(count).Tooltip(count)
		ui.Spacer()
		pnClearPlans(sel, nav)
	})
}

func pnClearPlans(sel Selection, nav func(Selection)) {
	if !sel.Subscription.Any() {
		pnFocus.skip()
		return
	}
	lift := ui.Row().Group().
		Label(Say("清除全部订阅筛选", "Clear all subscription filters")).
		Tooltip(Say("清除全部订阅筛选", "Clear all subscription filters"))
	pnTap(lift, func() {
		if lift.FocusVisible() {
			pnFocus.pass() // to the first of them
		}
		nav(pnTime.kept.clearFilters(sel))
	})
	lift.Style(s.Height(s.Fill), s.Padding(0, pnLiftPad), s.Align(s.Center), s.Radius(pnRadius), pnTouch(pnCard), pnNoHandle).Children(func() {
		pnText(Say("清除", "Clear"), pnSubHeadText, pnMute).Style(pnGroupInk(pnMute, pnInk))
	})
}

// pnSubRow shows an account link or a check box on pages with plan filters.
func pnSubRow(it pnSubItem, name navName, filter *Subs, tap func()) {
	ground, hover := s.Transparent, pnCard
	if name.on {
		ground, hover = pnSelect, pnRaise
	}
	row := pnTap(ui.Row().Group().Checked(name.on), tap)
	row.Style(s.Width(s.Fill), s.Height(pnNavHeight), s.Padding(0, pnNavPad), s.Gap(pnSubTailGap), s.Align(s.Center), s.Radius(pnRadius), s.Background(ground), pnTouch(hover))
	if name.on && filter != nil {
		row.Tooltip(it.pickedTip(filter.Count()))
	}
	row.Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(pnSubLogoGap)).Children(func() {
			it.drawName(name, filter)
		})
		if tip := it.warning(); tip != "" {
			pnSpot(pnWarn, Say("额度预警", "Quota at risk")).Tooltip(tip)
		}
	})
}

func (it pnSubItem) drawName(name navName, filter *Subs) {
	if filter != nil {
		name.mark()
	} else if name.on {
		ui.Box().Style(s.Position(s.Absolute), s.Left(-pnNavPad), s.Width(3), s.Height(pnNavIcon), s.Radius(1.5), s.Background(pnMarkInk))
	}
	logo, text := brandTint(it.sub, pnNavIcon, name.ink()), name.draw().Style(pnFit).TooltipTruncated()
	if filter != nil && filter.Any() && !name.on {
		it.stepBack(logo, text)
	}
}

// mark tells a filter from the link to a page: an empty square, which is filled
// while the subscription is picked.
func (n navName) mark() {
	ground, edge := s.Transparent, pnArrow
	if n.on {
		ground, edge = pnMarkInk, pnMarkInk
	}
	ui.Box().Style(s.Width(pnSubBox), s.Height(pnSubBox), s.Shrink(0), s.Radius(1), s.Margin(0, pnSubLead-pnSubLogoGap, 0, 0),
		s.Background(ground), s.BorderWidth(1), s.BorderColor(edge))
}

// pnToggleSub picks a subscription or lets go of it. The settings show none as
// picked, so there it opens the overview with this one alone.
func pnToggleSub(sub string, sel Selection, nav func(Selection)) {
	if sel.Period == periodQuota {
		sel.timeRange = usualRange(sel.Page)
	}
	sel.Account = ""
	if sel.Page == "config" {
		sel = Selection{timeRange: pnTime.kept.rangeOf("")}
	}
	switch {
	case sel.Subscription == Subs(sub):
		sel = pnTime.kept.clearFilters(sel)
	case pnIsOverview(sel.Page):
		sel.Subscription = Subs(sub)
	default:
		sel.Subscription = sel.Subscription.Toggle(sub)
	}
	nav(sel)
}

type pnSubItem struct {
	sub string
	quotaWarning
}

// quotaWarning is what an amber dot stands for.
type quotaWarning struct {
	risk  bool // a quota may run out before its reset
	spent bool // nothing is left of one
}

func (q *quotaWarning) add(limits ...Allowance) {
	for _, w := range limits {
		q.risk, q.spent = q.risk || w.Risk && !w.Stale, q.spent || w.spent()
	}
}

// stepBack quiets a row beside the picked ones until the pointer comes to it.
func (it pnSubItem) stepBack(logo, text ui.Element) {
	text.Style(pnGroupInk(pnMute, pnSub))
	if logoName(it.sub) == "claude" {
		logo.Style(pnGroupInk(pnClaude.Alpha(pnSubAside), pnClaude))
	} else {
		logo.Style(pnGroupInk(pnMute, pnSub))
	}
}

// warning is empty where there is no dot.
func (q quotaWarning) warning() string {
	switch {
	case q.spent:
		return Say("额度已用完", "A quota has run out")
	case q.risk:
		return Say("额度可能提前用完", "The quota may run out early")
	}
	return ""
}

// pickedTip keeps the warning and the action together for keyboard users.
func (it pnSubItem) pickedTip(picked int) string {
	tip := Say("已按此订阅筛选，再次点击取消", "Filtering by this plan; click again to clear")
	if picked > 1 {
		tip = fmt.Sprintf(Say("已选 %d 个订阅，再次点击移除此项", "One of %d selected plans; click again to remove"), picked)
	}
	if warning := it.warning(); warning != "" {
		tip = warning + "\n" + tip
	}
	return tip
}

// pnSubs lists the subscriptions that were found, then any other that has a
// reading or is in the current filter.
func pnSubs(v *Screen) []pnSubItem {
	at := map[string]int{}
	var out []pnSubItem
	add := func(sub string, limits ...Allowance) {
		if sub == "" {
			return
		}
		i, ok := at[sub]
		if !ok {
			i = len(out)
			at[sub] = i
			out = append(out, pnSubItem{sub: sub})
		}
		out[i].add(limits...)
	}
	for _, one := range v.Found {
		add(one.Subscription)
	}
	for _, w := range v.Windows {
		add(w.Subscription, w)
	}
	for _, o := range v.Observations {
		add(o.Subscription, newReading(o, pnNow(v)).limit)
	}
	for _, sub := range v.Select.Subscription.List() {
		add(sub)
	}
	return out
}
