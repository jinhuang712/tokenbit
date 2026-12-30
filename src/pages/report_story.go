package pages

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The largest changes of a week in words. Each sentence only sets figures of the
// table side by side: which plan or model moved along is known, and why is not.

const (
	storyLines  = 2   // changes that are told
	storyLeast  = 5   // a change that is smaller, in percent or in points, is not worth telling
	storyShare  = .25 // of a change, that something has to have moved to be named beside it
	storyText   = 13
	storyLead   = 18
	storyBullet = 5
	pnStoryGap  = 18 // to the title of the chart below
)

// storyLine is one change in words.
type storyLine struct {
	text string
	size float64 // of the change, from 0 to 100
	must bool    // it is told in any case
}

func pnWeekStory(v *Screen) {
	lines := weekStory(v)
	if len(lines) == 0 {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(2)).Children(func() {
		for _, line := range lines {
			ui.Row().Style(s.Width(s.Fill), s.Shrink(0), s.Align(s.Start), s.Gap(pnTitleGap)).Children(func() {
				ui.Row().Style(s.Width(pnTitleIcon), s.Height(storyLead), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Box().Style(s.Width(storyBullet), s.Height(storyBullet), s.Radius(1), s.Background(pnIcon))
				})
				pnText(line, storyText, pnSub).Style(pnShare(1), s.FixedLineHeight(storyLead), s.FontFeatures(pnDigits))
			})
		}
	})
	pnSpace(pnStoryGap)
}

// weekStory has the largest changes, in the order of the table.
func weekStory(v *Screen) []string {
	if v.Weekly == nil || v.Total.Requests == 0 && v.Previous.Requests == 0 {
		return nil
	}
	before, _ := v.weekNames()
	if v.Previous.Requests == 0 {
		return []string{before + Say("没有用量记录，无法比较", ": no usage on record, so nothing to compare")}
	}
	lines := []storyLine{tokenStory(v), moneyStory(v), speedStory(v), quotaStory(v.Weekly)}
	if told := largest(lines); len(told) > 0 {
		return told
	}
	return []string{Say("与"+before+"相比变化不大", "Little has changed from the week before")}
}

func largest(lines []storyLine) []string {
	order := make([]int, len(lines))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(lines[b].size, lines[a].size) })
	for _, i := range order[:min(storyLines, len(order))] {
		lines[i].must = lines[i].must || lines[i].size >= storyLeast
	}
	var out []string
	for _, l := range lines {
		if l.must {
			out = append(out, l.text)
		}
	}
	return out
}

// changeSize is how much of the larger figure a change makes up, in percent.
func changeSize(before, now float64) float64 {
	if most := max(before, now); most > 0 {
		return math.Abs(now-before) / most * 100
	}
	return 0
}

// movement writes a change as the table does, a figure of nothing as zero.
func movement(before, now float64, figure func(float64) string) string {
	say := func(n float64) string {
		if n == 0 {
			return "0"
		}
		return figure(n)
	}
	return say(before) + " → " + say(now)
}

func inBrackets(text string) string { return Say("（"+text+"）", " ("+text+")") }

func tokenStory(v *Screen) storyLine {
	before, now := float64(v.Previous.Token), float64(v.Total.Token)
	var models []mover
	for _, m := range v.Weekly.Models {
		models = append(models, mover{m.Model, m.Tokens})
	}
	text := Say("用量 ", "Usage ") + movement(before, now, tokenFigure) + inBrackets(percentText(before, now))
	return storyLine{text: text + movedAlong(models, now-before, tokenFigure), size: changeSize(before, now)}
}

// moneyStory gives no percentage where some requests have no price: the known
// part can grow while the whole does not.
func moneyStory(v *Screen) storyLine {
	name, before, now := Say("等价估值", "API value"), spent(v.Previous), spent(v.Total)
	if before == nil || now == nil {
		return storyLine{text: name + Say("缺少价格信息，无法比较", " has no prices to compare"), must: true}
	}
	if max(*before, *now) < 1 {
		return storyLine{}
	}
	text := name + " " + movement(*before, *now, moneyFigure)
	moreBefore, _ := pnUnpriced(v.Previous)
	more, _ := pnUnpriced(v.Total)
	if moreBefore+more != "" {
		text = name + " " + moneyFigure(*before) + moreBefore + " → " + moneyFigure(*now) + more
		text += inBrackets(Say("仅计有价格的请求，变化不完整", "priced requests only, so the change is incomplete"))
		return storyLine{text: text, must: true}
	}
	if delta := moneyChange(*before, *now); delta != "—" {
		text += inBrackets(delta)
	}
	var plans []mover
	for _, sub := range v.Weekly.Subscriptions {
		if !sub.Partial {
			plans = append(plans, mover{SubscriptionName(sub.Subscription), sub.USD})
		}
	}
	if len(v.Weekly.Subscriptions) > 1 { // one alone would only repeat the sum
		text += movedAlong(plans, *now-*before, moneyFigure)
	}
	return storyLine{text: text, size: changeSize(*before, *now)}
}

// speedStory tells where the listed models went the other way than the average
// of all of them.
func speedStory(v *Screen) storyLine {
	c := v.Weekly.Speed
	if c.Before == nil || c.Now == nil {
		return storyLine{}
	}
	line := storyLine{size: changeSize(*c.Before, *c.Now)}
	line.text = Say("平均速度 ", "Average speed ") + movement(*c.Before, *c.Now, pnSpeed) + Say("", " tokens/s") + inBrackets(percentText(*c.Before, *c.Now))
	used := usedModels(v.Weekly)
	listed := used[:min(pnReportSpeeds, len(used))]
	against := movedAgainst(listed, *c.Now-*c.Before)
	if len(against) == 0 || line.size < storyLeast {
		return line
	}
	line.must = true
	who := strings.Join(against, " and ")
	who = Say(" "+strings.Join(against, "、")+" ", who)
	if len(against) == pnReportSpeeds {
		who = fmt.Sprintf(Say("用量最多的 %d 个模型", "the %d most used models"), pnReportSpeeds)
	}
	turned := Say("变慢", " slowed")
	if *c.Now < *c.Before {
		turned = Say("变快", " sped up")
	}
	line.text += Say("，但", ", but ") + who + turned
	if len(listed) < len(used) {
		line.text += Say("；平均值还包含未列出的模型", "; the average has other models in it")
	}
	return line
}

// movedAgainst names the models whose speed went the other way.
func movedAgainst(models []index.WeekModel, way float64) []string {
	var out []string
	for _, m := range models {
		if m.Speed.Before == nil || m.Speed.Now == nil {
			continue
		}
		if (math.Round(*m.Speed.Now)-math.Round(*m.Speed.Before))*way < 0 {
			out = append(out, m.Model)
		}
	}
	return out
}

func quotaStory(w *index.Weekly) storyLine {
	if w.Quota.Before == nil || w.Quota.Now == nil {
		return storyLine{}
	}
	before, now := *w.Quota.Before, *w.Quota.Now
	text := Say("最高周额度使用率 ", "Highest weekly quota use ") + shareFigure(before) + " → " + shareFigure(now) + inBrackets(pointsText(before, now))
	if len(w.Subscriptions) > 1 {
		text += quotaLeaders(w)
	}
	return storyLine{text: text, size: math.Abs(now - before)}
}

// quotaLeaders names the peak holders, even when a plan had readings
// in only one week. A peak is not the sum of the plans' movements.
func quotaLeaders(w *index.Weekly) string {
	var before, now []string
	for _, sub := range w.Subscriptions {
		q, name := sub.Quota, SubscriptionName(sub.Subscription)
		if q.Before != nil && *q.Before == *w.Quota.Before {
			before = append(before, name)
		}
		if q.Now != nil && *q.Now == *w.Quota.Now {
			now = append(now, name)
		}
	}
	if len(before) == 0 || len(now) == 0 {
		return ""
	}
	sep := Say("、", ", ")
	if slices.Equal(before, now) {
		return Say("，两周均为 ", ", both on ") + strings.Join(now, sep)
	}
	return Say("，", ", ") + strings.Join(before, sep) + " → " + strings.Join(now, sep)
}

// mover is a part of a figure, and how that part changed.
type mover struct {
	name string
	index.Change
}

// movedAlong names the part that moved most in the way of the whole, if any did
// so by enough to matter.
func movedAlong(parts []mover, way float64, figure func(float64) string) string {
	var most float64
	var best mover
	for _, part := range parts {
		if part.Before == nil || part.Now == nil {
			continue
		}
		if by := (*part.Now - *part.Before) * math.Copysign(1, way); by > most {
			most, best = by, part
		}
	}
	if most == 0 || most < storyShare*math.Abs(way) {
		return ""
	}
	return fmt.Sprintf(Say("，其中 %s %s", ", with %s %s"), best.name, movement(*best.Before, *best.Now, figure))
}
