package pages

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The report tells what changed: the money of each day against the week
// before, then the key figures of every page side by side.

const (
	pnWeekPlot  = 120 // fifteen blocks
	pnWeekLine  = 1.7
	pnWeekKinds = toolKinds + 1 // the tools, and usage that points to no subscription
	centsPerUSD = 100
)

var (
	pnWeeks       = []named{{"1", words{"上周", "Last week"}}, {"0", words{"本周", "This week"}}}
	pnWeekTones   = append(append([]s.Color{}, pnTools[:]...), pnIcon)
	pnWeekKindSub = [pnWeekKinds]string{"claude", "chatgpt", "google-ai-ultra", "opencode-go", "unknown"}
)

func pnReport(v *Screen, nav func(Selection)) {
	pnPage("report", func() {
		pnHeader(v, func() {
			pnSegment(pnWeeks, strconv.Itoa(v.at().Week), func(week string) {
				n := v.at()
				n.Week, _ = strconv.Atoi(week)
				nav(n)
			})
		})
	}, func() {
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

// weekDays holds the cents of the days of a week, by kind.
type weekDays struct {
	days   []point // up to today
	kinds  [][pnWeekKinds]int64
	before [pnDaysInWeek]weekDay // the whole week before
}

type weekDay struct {
	total int64
	kinds [pnWeekKinds]int64
}

func weekKind(sub string) int {
	for kind, name := range pnWeekKindSub {
		if name == sub {
			return kind
		}
	}
	return toolKinds
}

func newWeekDays(v *Screen) weekDays {
	var w weekDays
	if v.Weekly == nil {
		return w
	}
	first := index.Midnight(v.From.Local())
	for day := first; day.Before(v.Until); day = day.AddDate(0, 0, 1) {
		w.days = append(w.days, point{At: day})
	}
	w.kinds = make([][pnWeekKinds]int64, len(w.days))
	for _, d := range v.Weekly.Days {
		var one weekDay
		for sub, usd := range d.USD {
			cents := int64(usd*centsPerUSD + .5)
			one.kinds[weekKind(sub)] += cents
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
		pnPlotTitle(Say("每日金额", "Daily value"), func() { pnWeekLegend(v, week) })
		if week.top() == 0 {
			pnText(Say("两周都没有可以计价的用量", "Neither week has usage with a price"), 13, pnMute)
			return
		}
		plot := weekPlot{week: week, open: v.Select.Week == 0}
		plot.show()
	})
}

// kindTotals is what every subscription was worth over both weeks.
func (w weekDays) kindTotals() (sums [pnWeekKinds]int64) {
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
	if v.Select.Subscription == "" {
		for kind, sum := range week.kindTotals() {
			if sum >= centsPerUSD {
				pnWeekKey(kind)
			}
		}
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
		ui.Box().Style(s.Width(16), s.Height(1.5), s.Radius(1), s.Background(pnWeekGrey))
		pnText(v.weekBefore(), 12, pnMute)
	})
}

func pnWeekKey(kind int) {
	name := SubscriptionName(pnWeekKindSub[kind])
	ui.Row().Style(s.Align(s.Center), s.Gap(6)).Label(name).Tooltip(name).Children(func() {
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(1), s.Background(pnWeekTones[kind]))
		if kind == toolKinds {
			pnText(name, 12, pnMute)
			return
		}
		brandTint(pnWeekKindSub[kind], 14, pnSub)
	})
}

// weekDayTip sets a day beside the same day a week earlier.
func weekDayTip(week weekDays, first time.Time, day int) chartTip {
	at := first.AddDate(0, 0, day)
	before, now := week.before[day], weekDay{}
	tip := chartTip{head: pnWeekdayName(at), columns: [2]string{at.AddDate(0, 0, -pnDaysInWeek).Format(dayLayout()), at.Format(dayLayout())}, width: 46}
	if day < len(week.days) {
		now = weekDay{week.days[day].Total, week.kinds[day]}
	}
	figure := func(cents int64) string {
		if cents == 0 {
			return "—"
		}
		return pnDollars(float64(cents) / centsPerUSD)
	}
	for kind, tone := range pnWeekTones {
		if before.kinds[kind]+now.kinds[kind] > 0 {
			tip.rows = append(tip.rows, tipRow{tone: tone, name: SubscriptionName(pnWeekKindSub[kind]), aside: figure(before.kinds[kind]), value: figure(now.kinds[kind])})
		}
	}
	tip.rows = append(tip.rows, tipRow{tone: s.Transparent, name: Say("合计", "Total"), aside: figure(before.total), value: figure(now.total)})
	return tip
}
