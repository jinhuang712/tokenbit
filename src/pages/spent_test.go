package pages

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// An empty quota is the last thing to overlook, and has nothing left to risk.
func TestAnEmptyQuotaIsMarked(t *testing.T) {
	spent := left("codex", "chatgpt", "a", weeklyWindowMinutes, 0)
	ended := spent
	ended.Ended = true
	for name, c := range map[string]struct {
		window Allowance
		want   bool
	}{
		"nothing left": {spent, true},
		"some left":    {left("codex", "chatgpt", "a", weeklyWindowMinutes, 40), false},
		"an old read":  {stale(spent, 12*24*time.Hour), false},
		"reset since":  {ended, false},
	} {
		v := sidebarScreen(Selection{})
		v.Windows = []Allowance{c.window}
		if got := panelInks(openGlance(t, v, 300), pnWarn) > 0; got != c.want {
			t.Errorf("%s: amber in the panel is %v", name, got)
		}
		eachLanguage(t, func(bool) {
			warning := ""
			if c.want {
				warning = Say("额度已用完", "A quota has run out")
			}
			i := slices.IndexFunc(pnSubs(v), func(it pnSubItem) bool { return it.sub == "chatgpt" })
			if got := pnSubs(v)[i].warning(); got != warning {
				t.Errorf("%s: the plan warns %q, not %q", name, got, warning)
			}
			rows := planRows(v, pnSubs(v))
			i = slices.IndexFunc(rows, func(row planRow) bool { return row.key.Account == "a" })
			if got := rows[i].warning(); got != warning {
				t.Errorf("%s: the account warns %q, not %q", name, got, warning)
			}
		})
	}
}

func TestAPlanAboveItsEstimateSaysSo(t *testing.T) {
	v := planScreen()
	eachLanguage(t, func(bool) {
		used, whole := 6043.0, 5960.0
		v.Expected.PeriodUSD, v.Expected.UsedShare, v.Expected.LowerBound = &whole, nil, true
		v.Expected.Used.Estimate, v.Expected.Used.Priced = &used, v.Expected.Used.Count
		if tt := openAt(t, v, WindowWidth, 1200, 1); !tt.HasExactText(Say("·  已超过整期预估 $5,960", "·  above the $5,960 estimate")) {
			t.Errorf("%q", tt.Texts())
		}
		share := .2
		used, v.Expected.UsedShare = 1200, &share
		if tt := openAt(t, v, WindowWidth, 1200, 1); !tt.HasExactText(Say("/  整期预估 $5,960+", "/  Est. full period $5,960+")) {
			t.Errorf("%q", tt.Texts())
		}
	})
}

func TestAnAccountAboveItsEstimateHasItsShare(t *testing.T) {
	v := ledgerScreen()
	v.Ledger[1].Accounts[0].USD = 250 // of 200
	tt := openAt(t, v, WindowWidth, 1200, 1)
	if !tt.HasExactText(overShare) {
		t.Errorf("%q", tt.Texts())
	}
	for share, want := range map[float64]string{0: "0%", .004: "<1%", .43: "43%", .997: ">99%", 1: "100%"} {
		if got := ledgerShare(&share); got != want {
			t.Errorf("%g is %q, not %q", share, got, want)
		}
	}
}

func TestALowerBoundGivesItsReason(t *testing.T) {
	v := ledgerScreen()
	e := v.Ledger[1]
	e.Value.LowerBound = true
	const price, over = "部分额度或用量缺少价格信息", "有账号的已用超过其预估"
	for _, accountOver := range []bool{false, true} {
		e.Value.AccountOver = accountOver
		tip := ledgerTip(e, v.billing("claude", e.Value), overviewNow, v.accountNames("claude").of)
		if strings.Contains(tip, over) != accountOver || strings.Contains(tip, price) == accountOver {
			t.Errorf("an account above its estimate is %v: %q", accountOver, tip)
		}
	}
}

func TestACycleNamesBothEndsAsDates(t *testing.T) {
	at := func(month time.Month, day, hour int) time.Time {
		return time.Date(2026, month, day, hour, 0, 0, 0, time.Local)
	}
	now := at(12, 22, 16)
	for _, c := range []struct {
		start, reset time.Time
		zh, en       string
	}{
		{at(12, 22, 14), at(12, 22, 19), "今天 14:00 → 19:00 重置", "Today 14:00 → Resets 19:00"},
		{at(12, 21, 22), at(12, 22, 18), "12/21 22:00 → 今天 18:00 重置", "Dec 21, 22:00 → Resets today 18:00"},
		{at(12, 17, 9), at(12, 24, 9), "12/17 09:00 → 周四 12/24 09:00 重置", "Dec 17, 09:00 → Resets Thu Dec 24, 09:00"},
	} {
		eachLanguage(t, func(bool) {
			if got, want := (Allowance{Start: c.start, Reset: c.reset}).cycleReset(now), Say(c.zh, c.en); got != want {
				t.Errorf("%q, not %q", got, want)
			}
		})
	}
}

func TestAnAccountWithoutUsageIsNamed(t *testing.T) {
	v := planScreen()
	v.Aliases, v.Total = map[string]string{"b": "Work"}, stats{}
	name := v.planName(AccountKey{"chatgpt", "b"})
	if got, want := pnNoUsage(v), "近 7 天未记录到 "+name+" 用量"; got != want || name == "ChatGPT" {
		t.Errorf("%q, not %q", got, want)
	}
	if evidence := "账号归属可能含推断"; openAt(t, v, WindowWidth, 1200, 1).HasExactText(evidence) {
		t.Error("inferred the account of no usage")
	}
}
