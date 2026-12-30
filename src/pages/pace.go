package pages

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// Every figure is a percentage of the full window. The target starts at
// the last refill. The allowance ahead spends only what is still available.
type quotaPace struct {
	target, used, budget, reserve float64
	until                         time.Time
}

func (w Allowance) pace(now time.Time) (quotaPace, bool) {
	if w.Stale || w.Ended || w.Remaining == nil || w.AsOf.After(now) || now.Sub(w.AsOf) > meter.WindowTTL || !w.Reset.After(now) || w.Minutes <= 0 {
		return quotaPace{}, false
	}
	// An unused rolling window can show a moving reset before the first request.
	if !w.Fixed && *w.Remaining == fullRemaining {
		return quotaPace{}, false
	}
	span := time.Duration(w.Minutes) * time.Minute
	start, initial := w.paceStart()
	if start.After(now) || w.AsOf.Before(w.Refill.At) {
		return quotaPace{}, false
	}
	step := time.Hour
	if span > hoursPerDay*time.Hour || w.Monthly {
		step *= hoursPerDay
	}
	left := w.Reset.Sub(now)
	step = min(step, left)
	budget := *w.Remaining * (float64(step) / float64(left))
	return quotaPace{
		target: initial + (100-initial)*float64(now.Sub(start))/float64(w.Reset.Sub(start)),
		used:   100 - *w.Remaining, budget: budget, reserve: *w.Remaining - budget, until: now.Add(step),
	}, true
}

func (w Allowance) paceStart() (time.Time, float64) {
	start := w.Start
	if start.IsZero() {
		sample := meter.Sample{Minutes: w.Minutes, Reset: w.Reset}
		if w.Monthly {
			sample.Period = "monthly"
		}
		start = sample.CycleStart(nil)
	}
	if !w.Refill.At.Before(start) {
		return w.Refill.At, w.Refill.After
	}
	return start, 0
}

func pacePercent(points float64) string {
	if points > 0 && points < .05 {
		return "<0.1%"
	}
	return pnDec(points) + "%"
}

func (q quotaPace) difference() (string, s.Color) {
	delta := math.Round((q.used-q.target)*10) / 10
	if delta == 0 {
		return Say("与均摊进度一致", "On pace"), pnSub
	}
	if delta < 0 {
		return fmt.Sprintf(Say("比均摊进度少用 %s 个百分点", "%s percentage points below pace"), pnDec(-delta)), pnSub
	}
	return fmt.Sprintf(Say("比均摊进度多用 %s 个百分点", "%s percentage points above pace"), pnDec(delta)), pnWarn
}

func (q quotaPace) advice(w Allowance, now time.Time) (label, unit, note string) {
	switch {
	case w.Monthly:
		unit = Say("月额度", "of monthly limit")
	case w.Minutes == weeklyWindowMinutes:
		unit = Say("周额度", "of weekly limit")
	default:
		unit = Say("窗口额度", "of this limit")
	}
	if q.budget == 0 || q.until.Equal(w.Reset) {
		return Say("重置前可用", "Available until reset"), unit, ""
	}
	label = Say("未来 1 小时建议用量", "Suggested next hour")
	if q.until.Sub(now) > time.Hour {
		label = Say("未来 24 小时建议用量", "Suggested next 24 hours")
	}
	note = fmt.Sprintf(Say("%s 至少留 %s", "%s · keep %s"), QuotaMoment(q.until, now), pacePercent(q.reserve))
	return
}

func (q quotaPace) draw(w Allowance, now time.Time) {
	delta, ink := q.difference()
	title, unit, foot := q.advice(w, now)
	target, used := pacePercent(q.target), pacePercent(q.used)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(24)).Children(func() {
		ui.Column().Style(pnShare(2), s.Gap(7)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				glyph("gauge", 14, pnIcon)
				pnText(Say("按时间均摊", "Even pace"), 13, pnSub)
				pnDigitsText(target, 15, pnInk, s.Semibold)
				ui.Spacer()
				pnText(Say("实际已用", "Used"), 13, ink)
				pnDigitsText(used, 15, ink, s.Semibold)
			})
			q.bar()
			pnText(delta, 12, ink).Style(s.FontFeatures(pnDigits))
		})
		ui.Box().Style(s.Width(1), s.Height(70), s.Background(pnRule))
		ui.Column().Style(pnShare(1), s.Gap(5)).Children(func() {
			pnText(title, 12.5, pnSub)
			ui.Row().Style(s.Align(s.Baseline), s.Gap(7)).Children(func() {
				pnDigitsText(pacePercent(q.budget), 23, pnInk, s.Medium)
				pnText(unit, 12, pnSub)
			})
			if foot != "" {
				pnText(foot, 12, pnSub).Style(s.FontFeatures(pnDigits))
			}
		})
	})
}

func (q quotaPace) bar() {
	ui.Box().Style(s.Width(s.Fill), s.Height(18)).Draw(func(p *ui.Painter, r ui.Rect) {
		const gap, height = 2, 8
		n := max(1, int(r.W/6))
		pitch := (r.W + gap) / float32(n)
		target := r.W * float32(q.target/100)
		used := r.W * float32(q.used/100)
		for i := range n {
			x := float32(i) * pitch
			rect := ui.Rect{X: r.X + x, Y: r.Y + (r.H-height)/2, W: pitch - gap, H: height}
			p.Fill(rect, pnOff, 1)
			if x >= used {
				continue
			}
			ink := pnQuotaInk
			if x >= target {
				ink = pnWarn
			}
			rect.W = min(rect.W, used-x)
			p.Fill(rect, ink, 1)
		}
		p.Fill(ui.Rect{X: r.X + min(target, r.W-2), Y: r.Y, W: 2, H: r.H}, pnBright, 1)
	})
}
