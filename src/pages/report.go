package pages

import (
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// The report tells what changed: the largest changes in words, the money of each
// day against the week before, then the key figures of every page side by side.

const (
	pnWeekPlot  = 120 // fifteen blocks
	pnWeekLine  = 1.7
	centsPerUSD = 100
)

var (
	pnWeeks    = []named{{"1", words{"上周", "Last week"}}, {"0", words{"本周", "This week"}}}
	pnToolSubs = [toolKinds]string{"claude", "chatgpt", "google-ai-ultra", "opencode-go"}
)

func pnReport(v *Screen, nav func(Selection)) {
	pnPage("report", func() {
		pnHeader(v, nav, func() {
			pnText(Say("自然周 · 周一起", "Calendar week · Mon–Sun"), 12, pnSub).Style(pnFit)
			pnSegment(pnWeeks, strconv.Itoa(v.at().Week), func(week string) {
				n := v.at()
				n.Week, _ = strconv.Atoi(week)
				nav(n)
			})
		})
	}, func() {
		pnWeekStory(v)
		pnWeekDays(v)
		pnSpace(8)
		pnReportTable(v)
	})
}

// weekBefore names the week that the figures are compared with.
func (v *Screen) weekBefore() string {
	if v.Select.Week == 0 {
		return Say("上周", "Last week")
	}
	return Say("前一周", "The week before")
}

// weekDays holds the cents of the days of a week, by subscription.
type weekDays struct {
	subs   []string              // in the order they stack, usage that points to none last
	days   []point               // up to today
	kinds  [][]int64             // of each of these days, by subs
	before [pnDaysInWeek]weekDay // the whole week before
}

type weekDay struct {
	total int64
	kinds []int64 // by subs
}

// weekSubs are the subscriptions of the built-in tools, and every other that
// some day names.
func weekSubs(days []index.WeekDay) []string {
	var others []string
	for _, d := range days {
		for sub := range d.USD {
			if !slices.Contains(pnToolSubs[:], sub) && !slices.Contains(others, sub) && sub != "" && sub != meter.Unknown {
				others = append(others, sub)
			}
		}
	}
	return slices.Concat(pnToolSubs[:], inCatalogOrder(others, pnCatalog().CandidateRank), []string{meter.Unknown})
}

func (w weekDays) kind(sub string) int {
	if kind := slices.Index(w.subs, sub); kind >= 0 {
		return kind
	}
	return len(w.subs) - 1
}

// tones are the colours of the subscriptions.
func (w weekDays) tones() []s.Color {
	out := make([]s.Color, len(w.subs))
	for kind, sub := range w.subs {
		if out[kind] = pnIcon; sub != meter.Unknown {
			out[kind] = subscriptionTone(sub)
		}
	}
	return out
}

func newWeekDays(v *Screen) weekDays {
	var w weekDays
	if v.Weekly == nil {
		return w
	}
	w.subs = weekSubs(v.Weekly.Days)
	first := index.Midnight(v.From.Local())
	for day := first; day.Before(v.Until); day = index.MidnightAfter(day, 1) {
		w.days = append(w.days, point{At: day})
		w.kinds = append(w.kinds, make([]int64, len(w.subs)))
	}
	for i := range w.before {
		w.before[i].kinds = make([]int64, len(w.subs))
	}
	for _, d := range v.Weekly.Days {
		one := weekDay{kinds: make([]int64, len(w.subs))}
		for sub, usd := range d.USD {
			cents := int64(usd*centsPerUSD + .5)
			one.kinds[w.kind(sub)] += cents
			one.total += cents
		}
		switch i := daysBetween(first, d.Day); {
		case i >= 0 && i < len(w.days):
			w.days[i].Total, w.kinds[i] = one.total, one.kinds
		case i < 0 && i >= -pnDaysInWeek:
			w.before[i+pnDaysInWeek] = one
		}
	}
	return w
}

func (w weekDays) top() int64 {
	top, _ := pnTop(w.days)
	for _, d := range w.before {
		top = max(top, d.total)
	}
	return top
}

func pnWeekDays(v *Screen) {
	week := newWeekDays(v)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle("price", Say("每日估值", "Daily value"), func() { pnWeekLegend(v, week) })
		if week.top() == 0 {
			pnText(Say("这两周没有可计价的用量", "Neither week has usage with a price"), 13, pnMute)
			return
		}
		plot := weekPlot{week: week, open: v.Select.Week == 0}
		plot.show()
	})
}

// kindTotals is what every subscription was worth over both weeks.
func (w weekDays) kindTotals() []int64 {
	sums := make([]int64, len(w.subs))
	for kind := range sums {
		for _, d := range w.before {
			sums[kind] += d.kinds[kind]
		}
		for _, d := range w.kinds {
			sums[kind] += d[kind]
		}
	}
	return sums
}

func pnWeekLegend(v *Screen, week weekDays) {
	if v.Select.Subscription.One() == "" {
		tones := week.tones()
		for kind, sum := range week.kindTotals() {
			if sum >= centsPerUSD {
				pnWeekKey(week.subs[kind], tones[kind])
			}
		}
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
		ui.Box().Style(s.Width(16), s.Height(1.5), s.Radius(1), s.Background(pnWeekGrey))
		pnText(v.weekBefore(), 12, pnMute)
	})
}

func pnWeekKey(sub string, tone s.Color) {
	name := SubscriptionName(sub)
	ui.Row().Style(s.Align(s.Center), s.Gap(6)).Label(name).Tooltip(name).Children(func() {
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(1), s.Background(tone))
		if sub == meter.Unknown {
			pnText(name, 12, pnMute)
			return
		}
		brandTint(sub, 14, pnSub)
	})
}

// weekDayTip sets a day beside the same day a week earlier.
func weekDayTip(week weekDays, first time.Time, day int) chartTip {
	at := index.MidnightAfter(first, day)
	before, now := week.before[day], weekDay{kinds: make([]int64, len(week.subs))}
	tip := chartTip{head: pnWeekdayName(at), columns: [2]string{index.MidnightAfter(first, day-pnDaysInWeek).Format(dayLayout()), at.Format(dayLayout())}, width: 46}
	if day < len(week.days) {
		now = weekDay{week.days[day].Total, week.kinds[day]}
	}
	figure := func(cents int64) string {
		if cents == 0 {
			return "—"
		}
		return pnDollars(float64(cents) / centsPerUSD)
	}
	for kind, tone := range week.tones() {
		if before.kinds[kind]+now.kinds[kind] > 0 {
			tip.rows = append(tip.rows, tipRow{tone: tone, name: SubscriptionName(week.subs[kind]), aside: figure(before.kinds[kind]), value: figure(now.kinds[kind])})
		}
	}
	tip.rows = append(tip.rows, tipRow{tone: s.Transparent, name: Say("合计", "Total"), aside: figure(before.total), value: figure(now.total)})
	return tip
}
