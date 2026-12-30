package pages

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

// When a subscription is charged, as the pages say it. A day that nobody has
// recorded is never made up: its periods are calendar months, and say so.

// billingBasis is what names the day that a period begins on.
type billingBasis int

const (
	byCalendar billingBasis = iota // nothing does, so it is a calendar month
	byRecord                       // the day that the owner recorded for the subscription
	byOfficial                     // the month of OpenCode Go starts again
	byDefault                      // the day that the owner recorded for every subscription
)

// billing is what is known of the next charge of a subscription, and of the
// period in sight.
type billing struct {
	basis    billingBasis
	day      int           // of the month, zero while none is known
	next     time.Time     // zero while no day is known
	month    time.Time     // when the official month ends, for whichever basis
	cycle    billingBasis  // of the period in sight, which can be another one
	cycleDay int           // zero unless the owner recorded it
	over     bool          // the period in sight has ended, so the next charge is not its own
	own      []accountBill // the accounts that are charged on another day
}

// accountBill is an account with a billing day of its own.
type accountBill struct {
	account string
	day     int
	next    time.Time
}

// billing finds the next charge of a subscription, the same on every page. e
// is the period in sight, if there is one. The day that the owner recorded for
// the subscription decides. The official month is a fact about it, so that
// goes before the day for all.
func (v *Screen) billing(sub string, e *index.ExpectedValue) billing {
	now, days := pnNow(v), v.Settings.BillingDays
	b := billing{month: v.officialMonth(sub), over: e != nil && !e.End.After(now)}
	switch {
	case days[sub] != 0:
		b.basis, b.day, b.next = byRecord, days[sub], nextBill(now, days[sub])
	case !b.month.IsZero():
		b.basis, b.day, b.next = byOfficial, b.month.Day(), b.month
	case days["default"] != 0:
		b.basis, b.day, b.next = byDefault, days["default"], nextBill(now, days["default"])
	}
	switch {
	case e != nil && e.ByLimits() && !b.month.IsZero() && e.End.Equal(b.month):
		b.cycle = byOfficial
	case days[sub] != 0:
		b.cycle, b.cycleDay = byRecord, days[sub]
	case days["default"] != 0:
		b.cycle, b.cycleDay = byDefault, days["default"]
	}
	for _, own := range v.accountBills(sub) {
		if own.day != b.day {
			b.own = append(b.own, own)
		}
	}
	return b
}

// officialMonth is when the running month of OpenCode Go ends, by its own
// newest reading. It is zero for the others, whose month is not when they
// charge.
func (v *Screen) officialMonth(sub string) time.Time {
	var month Allowance
	for _, w := range v.Windows {
		if sub != "opencode-go" || w.Subscription != sub || !w.Monthly || w.Remaining == nil || !w.Reset.After(pnNow(v)) {
			continue
		}
		if month.Reset.IsZero() || w.AsOf.After(month.AsOf) {
			month = w
		}
	}
	if month.Reset.IsZero() {
		return time.Time{}
	}
	return month.Reset.Local()
}

func nextBill(now time.Time, day int) time.Time {
	_, end := index.BillingRange(now, day, 0)
	return end
}

// accountBills are the accounts of a subscription with a day of their own.
func (v *Screen) accountBills(sub string) []accountBill {
	var out []accountBill
	for key, day := range v.Settings.BillingDays {
		if account, ok := strings.CutPrefix(key, sub+":"); ok {
			out = append(out, accountBill{account, day, nextBill(pnNow(v), day)})
		}
	}
	slices.SortFunc(out, func(a, b accountBill) int { return cmp.Compare(a.account, b.account) })
	return out
}

// byAccount reports days that are known for the accounts only.
func (b billing) byAccount() bool { return b.basis == byCalendar && len(b.own) > 0 }

// ownNext is the next charge of an account that has another day than its
// subscription, while the period in sight runs.
func (b billing) ownNext(account string) (time.Time, bool) {
	i := slices.IndexFunc(b.own, func(a accountBill) bool { return a.account == account })
	if i < 0 || b.over {
		return time.Time{}, false
	}
	return b.own[i].next, true
}

// of marks an account that is charged on another day than its subscription.
func (b billing) of(account string) string {
	next, ok := b.ownNext(account)
	if !ok {
		return ""
	}
	return fmt.Sprintf(Say("下次扣费 %s", "Bills %s"), next.Format(dayLayout()))
}

func nextText(next time.Time) string {
	return fmt.Sprintf(Say("下次扣费 %s", "Next bill %s"), next.Format(dayLayout()))
}

// tip says what the next charge and the period in sight go by, and which
// accounts have another day. A period that is over has no next charge.
func (b billing) tip(name func(account string) string) string {
	lines := b.nextLines()
	if b.over {
		lines = b.pastLines()
	}
	for _, a := range b.own {
		line := fmt.Sprintf(Say("%s：每月 %d 日扣费", "%s: billed on day %d"), name(a.account), a.day)
		if !b.over {
			line += fmt.Sprintf(Say("，下次 %s", ", next %s"), a.next.Format(dayLayout()))
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (b billing) nextLines() []string {
	var lines []string
	switch b.basis {
	case byRecord:
		lines = append(lines, fmt.Sprintf(Say("按登记的扣费日计算，%s", "By the recorded billing day. %s"), nextText(b.next)))
	case byOfficial:
		lines = append(lines, officialText(b.month))
	case byDefault:
		lines = append(lines, fmt.Sprintf(Say("采用默认的扣费日，%s", "By the default billing day. %s"), nextText(b.next)))
	default:
		return b.calendarLines()
	}
	return append(lines, b.otherCycle()...)
}

// otherCycle says that the period in sight goes by something else than the next
// charge.
func (b billing) otherCycle() []string {
	if b.cycle == b.basis {
		return nil
	}
	switch b.cycle {
	case byOfficial:
		return []string{fmt.Sprintf(Say("账期跟随 OpenCode Go 官方的每月额度重置时间：%s", "The cycle follows the official monthly quota of OpenCode Go, which resets %s"), b.month.Format(minuteLayout()))}
	case byDefault:
		return []string{Say("这里的账期仍按默认的扣费日统计", "The cycle shown still follows the default billing day")}
	case byCalendar, byRecord:
		return []string{Say("这里的账期仍按自然月统计", "The cycle shown is still a calendar month")}
	}
	return nil
}

func (b billing) pastLines() []string {
	switch b.cycle {
	case byRecord:
		return []string{fmt.Sprintf(Say("该账期按登记的扣费日（每月 %d 日）划分", "This cycle went by the recorded billing day, day %d of the month"), b.cycleDay)}
	case byDefault:
		return []string{fmt.Sprintf(Say("该账期按默认的扣费日（每月 %d 日）划分", "This cycle went by the default billing day, day %d of the month"), b.cycleDay)}
	case byCalendar, byOfficial:
		return b.calendarLines()
	}
	return b.calendarLines()
}

func (b billing) calendarLines() []string {
	if len(b.own) > 0 {
		return []string{Say("仅登记了各账号的扣费日，合计按自然月统计", "Only accounts have a billing day on record, so the sum is of a calendar month")}
	}
	return []string{Say("尚未登记扣费日，按自然月统计", "No billing day is on record, so this is a calendar month"), tellAgent()}
}

func officialText(month time.Time) string {
	return fmt.Sprintf(Say("依据 OpenCode Go 官方的每月额度重置时间：%s", "By the official monthly quota of OpenCode Go, which resets %s"), month.Format(minuteLayout()))
}

func tellAgent() string {
	return Say("可以将每月的扣费日告诉 Agent，由它登记", "Tell your agent which day you are charged, and it records the day")
}

// cycleSpan names the first and the last day of a billing period.
func cycleSpan(e *index.ExpectedValue) string {
	return e.From.Local().Format(dayLayout()) + " – " + e.End.Add(-time.Second).Local().Format(dayLayout())
}

// cycleText is the period of a subscription and its next charge. A period that
// is over has none.
func cycleText(e *index.ExpectedValue, b billing) string {
	if b.over {
		text := fmt.Sprintf(Say("账期 %s", "Cycle %s"), cycleSpan(e))
		if b.cycle == byCalendar {
			text += " · " + calendarMonth()
		}
		return text
	}
	what := nextText(b.next)
	switch {
	case b.byAccount():
		what = Say("按自然月（各账号单独扣费）", "Calendar month (accounts are billed apart)")
	case b.basis == byCalendar:
		what = Say("按自然月（未设扣费日）", "Calendar month (billing day not set)")
	}
	return fmt.Sprintf(Say("本账期 %s · %s", "Cycle %s · %s"), cycleSpan(e), what)
}

func calendarMonth() string { return Say("按自然月", "Calendar month") }
