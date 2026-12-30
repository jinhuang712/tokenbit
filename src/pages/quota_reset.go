package pages

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	pnResetRow       = 35
	pnResetCardWidth = 352 // period lengths, source and local timestamp
)

// settled is the window as far as it is known now. Once it has started again
// since it was read, its share says nothing any more.
func (a Allowance) settled(now time.Time) Allowance {
	reset := !a.Reset.IsZero() && !a.Reset.After(now)
	if reset || now.Sub(a.AsOf) > time.Duration(a.Minutes)*time.Minute {
		none := 0.0
		a.Remaining, a.Ended, a.Stale, a.Risk = &none, true, true, false
	}
	return a
}

// allReset is narrower than old. Even an old reading can still tell when
// its window will reset. Balances and other observations stand on their own.
func (a pnAccount) allReset() bool {
	return len(a.windows) > 0 && len(a.readings) == 0 &&
		!slices.ContainsFunc(a.windows, func(w Allowance) bool { return !w.Ended })
}

// Once the summary shows the age, the account name no longer needs it.
func (a pnAccount) ageByName() bool { return a.old() && !a.allReset() }

// pnResetCard keeps the source and exact time once for windows read together.
// The windows of a pool already stand next to one another.
func pnResetCard(a pnAccount, now time.Time) tipCard {
	var details []string
	var lines []tipLine
	for windows := a.windows; len(windows) > 0; {
		w := windows[0]
		lengths := []string{w.Length}
		windows = windows[1:]
		for len(windows) > 0 {
			next := windows[0]
			if next.Pool != w.Pool || next.Via != w.Via || next.Origin != w.Origin || !next.AsOf.Equal(w.AsOf) {
				break
			}
			lengths = append(lengths, next.Length)
			windows = windows[1:]
		}
		label := strings.TrimSpace(strings.Join(lengths, " / ") + " " + w.PoolName)
		line := tipSource(w.Via, cmp.Or(w.Origin, Say("来源", "Source")), tipRead(w.AsOf, now))
		line.name = label + " · " + line.name
		lines = append(lines, line)
		details = append(details, line.name+" · "+line.value)
	}
	card := tipCard{width: pnResetCardWidth, about: strings.Join(details, "\n")}
	card.add(lines...)
	return card
}

// pnResetSummary keeps the last read visible once none of the percentages apply.
func pnResetSummary(a pnAccount, now time.Time) {
	age := fmt.Sprintf(Say("%s读取", "read %s"), pnAgo(a.newest(), now))
	state := Say("已重置", "Reset")
	row := ui.Row().Label(state+Say("，", ", ")+age).Style(s.Align(s.Center), s.Gap(pnCellGap), s.Height(pnScopeTall), s.MinWidth(0))
	pnResetCard(a, now).over(row, pnTipAbove).Children(func() {
		glyph("history", pnWhenIcon, pnClock)
		pnText(state, pnScopeText, pnSub).Style(s.NoWrap(true))
		pnText("·  "+age, pnSmallFigure.length, pnMute).Style(pnFit)
	})
}
