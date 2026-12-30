package pages

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// billedScreen has a plan with one account, whose readings all agree.
func billedScreen() *Screen {
	v := ledgerScreen()
	v.Settings.BillingDays = map[string]int{"claude": 1}
	e := &v.Ledger[1]
	e.Accounts, e.Paid, e.ByReadings, e.Value.Used.Unassigned = nil, nil, false, e.Value.Used.Count
	e.Value.Accounts = []index.AccountValue{{Account: "org-a", WeekUSD: 190, LowUSD: 188, HighUSD: 192, Windows: 5}}
	return v
}

// ledgerCardOf is the card of a row, and what one hears instead of it.
func ledgerCardOf(v *Screen, row int) (card tipCard, about string) {
	e := v.Ledger[row]
	bill, name := v.billing(e.Subscription, e.Value), v.accountNames(e.Subscription).of
	return ledgerCard(e, bill, pnNow(v), name), ledgerTip(e, bill, pnNow(v), name)
}

func TestALedgerCardIsShortWhereAllAgrees(t *testing.T) {
	eachLanguage(t, func(bool) {
		v := billedScreen()
		want := Say("账期 12 月 1 日 – 12 月 31 日\n每周预估 账号 1 · $190\n估算依据 近 30 天的 5 个时段\n请求归属 按工具推断\n仅计本机，跨设备使用时估值可能偏低",
			"Billing cycle Dec 1 – Dec 31\nEst. per week $190 · Account 1\nBasis 5 periods in 30 days\nAttribution Inferred from tool\nExcludes usage on other devices")
		card, about := ledgerCardOf(v, 1)
		if got := cardTexts(card); got != want {
			t.Errorf("%q, want %q", got, want)
		}
		checkCard(t, "claude", card, about)
		v.Ledger[1].Value.Accounts[0].LowUSD = 100
		card, _ = ledgerCardOf(v, 1)
		if got := cardTexts(card); !strings.Contains(got, "\n"+Say("各时段 $100 – $190", "Range $100 – $190")+"\n") {
			t.Errorf("the readings do not agree, and the card says %q", got)
		}
	})
}

// What decides the cycle, what was paid and what makes a figure uncertain stay on
// the card.
func TestALedgerCardKeepsWhatMatters(t *testing.T) {
	v := ledgerScreen()
	v.Aliases = map[string]string{"org-a": "工作"}
	v.Settings.BillingDays = map[string]int{"default": 5, "claude:org-a": 9}
	v.Ledger[1].Value.Used.Priced, v.Ledger[1].Value.Used.Unassigned = 7, 3
	for row, wants := range [][]string{
		{"默认扣费日", "已用超过此估值"},
		{"下次扣费 1 月 5 日 · 默认扣费日", "单独扣费 工作 · 每月 9 日", "工作 $50", "请求归属 33% 按工具推断", "账号归属 按当时的额度数据", "2 次请求缺少价格信息"},
		{"额度月 12 月 1 日 – 12 月 31 日", "官方公布的上限", "本机用量 $1.00", "包括其他设备"},
	} {
		card, about := ledgerCardOf(v, row)
		checkCard(t, v.Ledger[row].Subscription, card, about)
		for _, want := range wants {
			if got := cardTexts(card); !strings.Contains(got, want) {
				t.Errorf("%s: no %q in %q", v.Ledger[row].Subscription, want, got)
			}
		}
	}
}

// A card with the room names each of a few accounts, and the first of many. The
// figure of them all outlasts theirs.
func TestALedgerCardNamesTheFirstAccounts(t *testing.T) {
	for accounts, want := range map[int]int{4: 4, 7: 6} {
		eachLanguage(t, func(bool) {
			card, _ := ledgerCardOf(crowdedScreen(accounts), 0)
			for room, want := range map[float32]int{card.height(): want, 0: 0} {
				named, all := 0, false
				for _, l := range card.within(room).lines() {
					if l.inset {
						named++
					}
					all = all || strings.HasSuffix(l.value, " · "+Amount(int64(accounts), "个账号", "account"))
				}
				if named != want || !all {
					t.Errorf("%d of %d accounts in %v, and the figure of all: %v", named, accounts, room, all)
				}
			}
		})
	}
}

func TestABillingCardSaysWhatADayGoesBy(t *testing.T) {
	month, next := on(2027, 1, 12).Add(8*time.Hour), on(2027, 1, 5)
	for name, c := range map[string]struct {
		b    billing
		want string
	}{
		"recorded":        {billing{basis: byRecord, cycle: byRecord, day: 5, next: next}, "下次扣费 1 月 5 日 · 已登记"},
		"by default":      {billing{basis: byDefault, cycle: byDefault, day: 5, next: next}, "下次扣费 1 月 5 日 · 默认扣费日"},
		"official":        {billing{basis: byOfficial, cycle: byCalendar, month: month, next: month}, "下次扣费 1 月 12 日 08:00\n依据 OpenCode Go 官方的每月额度重置时间\n这里的账期仍按自然月统计"},
		"on no day":       {billing{}, "尚未登记扣费日，按自然月统计\n" + tellAgent()},
		"over":            {billing{basis: byDefault, cycle: byRecord, cycleDay: 15, next: next, over: true}, "扣费日 每月 15 日 · 已登记"},
		"over, by months": {billing{basis: byRecord, day: 5, next: next, over: true}, "尚未登记扣费日，按自然月统计\n" + tellAgent()},
		"two apart":       {billing{own: []accountBill{{"a", 3, next}, {"b", 4, next}}}, "单独扣费 2 个账号\n仅登记了各账号的扣费日，合计按自然月统计"},
	} {
		if got := cardTexts(pnBillCard(c.b, func(string) string { return "A" })); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

var crowdedPlans = []string{"claude", "chatgpt", "google-ai-ultra", "opencode-go"}

// crowdedScreen has plans with as much to say of each as there can be, on a page
// that goes on below the window.
func crowdedScreen(accounts int) *Screen {
	v := ledgerScreen()
	v.Settings.BillingDays, v.Aliases = map[string]int{}, map[string]string{}
	full := v.Ledger[1]
	v.Ledger = nil
	for _, sub := range crowdedPlans {
		e, value := full, *full.Value
		value.LowerBound, value.Used.Unassigned, value.Used.Priced = true, 4, 5
		e.Subscription, e.Value, e.Accounts, value.Accounts = sub, &value, nil, nil
		for i := range accounts {
			id := fmt.Sprint(sub, " org-", i)
			v.Settings.BillingDays[sub+":"+id], v.Aliases[id] = i+1, fmt.Sprint("an account with a name that is far too long ", i)
			e.Accounts = append(e.Accounts, index.LedgerAccount{Account: id, USD: 100, Count: 4, Priced: 4})
			value.Accounts = append(value.Accounts, index.AccountValue{Account: id, WeekUSD: 1200, LowUSD: 1000, HighUSD: 2000, Windows: 3})
		}
		v.Ledger = append(v.Ledger, e)
	}
	return v
}

// The tip of a row is whole wherever the page is scrolled to in the smallest
// window, and with more accounts than anybody has.
func TestTheTipsOfTheLedgerFitTheWindow(t *testing.T) {
	for _, accounts := range []int{1, 2, 5} {
		eachLanguage(t, func(en bool) {
			for _, zoom := range []float32{.8, 1.5} {
				w, h := MinWindowSize("darwin", zoom)
				width, height := float32(w), float32(h)
				tt, seen := openAt(t, crowdedScreen(accounts), width, height, zoom), 0
				for step := range 8 {
					for _, sub := range crowdedPlans {
						name := SubscriptionName(sub)
						row := inSight(tt, name)
						if row.Bounds.W < width/2 || row.Bounds.H < pnLedgerRow*zoom {
							continue
						}
						checkTip(t, fmt.Sprintf("%s with %d accounts, English %v, at %v, step %d", name, accounts, en, zoom, step), tt, row.Bounds, ui.Rect{W: width, H: height})
						seen++
					}
					tt.MoveTo(ui.Point{})
					tt.Scroll(ui.Point{X: 600 * zoom, Y: 300 * zoom}, 0, 80*zoom)
					settle(t, tt)
				}
				if seen < 8 {
					t.Errorf("only %d rows in sight", seen)
				}
			}
		})
	}
}

func TestTheTipsOfASubscriptionFitTheWindow(t *testing.T) {
	const more = 6
	v := subscriptionScreen()
	v.Expected.LowerBound = true
	for i := range more {
		v.Expected.Accounts = append(v.Expected.Accounts, index.AccountValue{Account: fmt.Sprint("org-x", i), WeekUSD: 90, Windows: 1})
	}
	eachLanguage(t, func(en bool) {
		share, week := Say("估值使用率", "API value used (%)"), Say("每周等价估值", "Est. API value, week")
		all := fmt.Sprintf(Say("%s · %d 个账号", "%s · %d accounts"), pnTens(pnWeek(v.Expected)), 2+more)
		zoomedWindows(func(zoom, width, height float32) {
			tt := openAt(t, v, width, height, zoom)
			for name, want := range map[string]string{
				share: "70%", week: all, Say("整期等价估值", "Est. API value, full"): all,
				cycleText(v.Expected, v.billing("claude", v.Expected)): tellAgent(), "88": tipMoment(overviewNow.Add(24*time.Hour), overviewNow),
			} {
				at, ok := tt.Find(name)
				if !ok {
					t.Fatalf("no %q in %q", name, tt.Texts())
				}
				if _, said := checkTip(t, fmt.Sprintf("%s, English %v, at %v", name, en, zoom), tt, at, ui.Rect{W: width, H: height}); !slices.Contains(said, want) {
					t.Errorf("%s: no %q in %q", name, want, said)
				}
			}
		})
	})
}
