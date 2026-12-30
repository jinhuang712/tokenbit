package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

func TestAPaymentIsOnlySetAgainstUsageItIsFor(t *testing.T) {
	total, zero := 120., 0.
	const paid = "实付 $100.00"
	pay := func(kind, account string, cents int64) meter.Payment {
		return meter.Payment{Subscription: "claude", Kind: kind, Account: account, Cents: cents, At: overviewNow.AddDate(0, 0, -2)}
	}
	for name, c := range map[string]struct {
		change     func(v *Screen, e *index.LedgerEntry)
		words, why string
	}{
		"all known": {func(*Screen, *index.LedgerEntry) {}, paid + " · 已用估值为实付的 3.0 倍", ""},
		"with extra": {func(v *Screen, e *index.LedgerEntry) {
			e.Paid, v.Settings.Payments = &total, append(v.Settings.Payments, pay("extra", "org-a", 2000))
		}, "实付 $120.00（含额外费用 $20.00） · 已用估值为实付的 2.5 倍", ""},
		"nothing recorded": {func(_ *Screen, e *index.LedgerEntry) { e.Paid = nil }, "", ""},
		"zero":             {func(_ *Screen, e *index.LedgerEntry) { e.Paid = &zero }, "", ""},
		"no price":         {func(_ *Screen, e *index.LedgerEntry) { e.Value.Used.Estimate = nil }, paid, "没有可计价的用量"},
		"nothing used":     {func(_ *Screen, e *index.LedgerEntry) { e.Value.Used.Estimate = &zero }, paid, "没有可计价的用量"},
		"unknown account":  {func(_ *Screen, e *index.LedgerEntry) { e.Unnamed = 291 }, paid, "部分用量归属未知"},
		"all unnamed":      {func(_ *Screen, e *index.LedgerEntry) { e.Unnamed = 300; e.Accounts = nil }, paid, "部分用量归属未知"},
		"some prices":      {func(_ *Screen, e *index.LedgerEntry) { e.Value.Used.Priced = 7 }, paid, "部分请求缺少价格"},
		"official month":   {func(_ *Screen, e *index.LedgerEntry) { e.Value.QuotaMonth = true }, paid, "官方读数包括其他设备"},
		"extra alone": {func(v *Screen, _ *index.LedgerEntry) {
			v.Settings.Payments = []meter.Payment{pay("extra", "org-a", 10000)}
		}, "实付 $100.00（含额外费用 $100.00）", "未登记本期的订阅费"},
		"paid before the period": {func(v *Screen, _ *index.LedgerEntry) {
			v.Settings.Payments[0].At, v.Settings.Payments[1].At = overviewNow.AddDate(0, -1, 0), overviewNow.AddDate(0, 1, 0)
		}, "实付 $100.00（含额外费用 $100.00）", "未登记本期的订阅费"},
		"a reset without a fee": {func(v *Screen, _ *index.LedgerEntry) {
			v.Settings.Resets = []meter.Reset{{Subscription: "claude", Kind: "paid", At: overviewNow.Add(-time.Hour)}}
		}, paid, "有额外重置未登记费用"},
		"a reset of another plan": {func(v *Screen, _ *index.LedgerEntry) {
			v.Settings.Resets = []meter.Reset{{Subscription: "chatgpt", Kind: "paid", At: overviewNow.Add(-time.Hour)}}
		}, paid + " · 已用估值为实付的 3.0 倍", ""},
		"one account of two": {func(v *Screen, _ *index.LedgerEntry) {
			v.Settings.Payments = []meter.Payment{pay("subscription", "org-a", 10000)}
		}, paid, "部分账号未登记付款"},
		"no account named, of two": {func(v *Screen, _ *index.LedgerEntry) {
			v.Settings.Payments = []meter.Payment{pay("subscription", "", 10000)}
		}, paid, "部分账号未登记付款"},
		"no account named, of one": {func(v *Screen, e *index.LedgerEntry) {
			v.Settings.Payments, e.Accounts = []meter.Payment{pay("subscription", "", 10000)}, e.Accounts[:1]
		}, paid + " · 已用估值为实付的 3.0 倍", ""},
	} {
		v := ledgerScreen()
		e := &v.Ledger[1]
		c.change(v, e)
		got := v.ledgerPaid(*e)
		if got.words() != c.words || !strings.HasPrefix(got.why, c.why) || c.why == "" && got.why != "" {
			t.Errorf("%s: %q because %q, not %q because %q", name, got.words(), got.why, c.words, c.why)
		}
		card := tipCard{about: "before", parts: [][]tipLine{{{name: "first"}}, {{name: "last"}}}}
		got.explain(&card)
		if c.words == "" {
			if card.about != "before" || len(card.parts) != 2 {
				t.Errorf("%s: the card has %q", name, cardTexts(card))
			}
			continue
		}
		if said := cardTexts(card); !strings.HasPrefix(said, "first\n实付 $1") || !strings.HasSuffix(said, "\nlast") || !strings.Contains(said, c.why) || strings.Contains(said, " · 已用 ") != (c.why == "") {
			t.Errorf("%s: the card has %q", name, said)
		}
		if want := strings.TrimSpace("before\n" + c.words + "\n" + got.why); card.about != want {
			t.Errorf("%s: a reader hears %q, not %q", name, card.about, want)
		}
	}
}

func TestLedgerSaysWhatItsFiguresRestOn(t *testing.T) {
	entries := ledgerScreen().Ledger
	unknown := &index.ExpectedValue{From: entries[0].Value.From, End: entries[0].Value.End}
	entries[1].Value.Used.Unassigned, entries[2].Value.Used.Unassigned = 3, 9
	lower := *entries[1].Value
	lower.LowerBound = true
	eachLanguage(t, func(bool) {
		for _, c := range []struct {
			value *index.ExpectedValue
			now   time.Time
			want  string
		}{
			{entries[0].Value, overviewNow, Say("依据近 30 天的数据 · 已用超过预估", "Basis: Data of 30 days · used more than estimated")},
			{entries[1].Value, overviewNow, Say("依据近 30 天的 2 个时段 · 33% 按工具推断归属", "Basis: 2 periods in 30 days · 33% assigned by tool")},
			{entries[1].Value, entries[1].Value.End, Say("依据该期的 2 个时段 · 33% 按工具推断归属", "Basis: 2 periods in that cycle · 33% assigned by tool")},
			{&lower, overviewNow, Say("依据近 30 天的 2 个时段 · 现有数据只能估算下限 · 33% 按工具推断归属", "Basis: 2 periods in 30 days · the estimate is a lower bound · 33% assigned by tool")},
			{entries[2].Value, overviewNow, Say("按官方公布的上限预估 · 已用为官方读数 · 全部按工具推断归属", "By published limits · used is the official reading · All assigned by tool")},
			{unknown, overviewNow, Say("缺少额度数据，无法预估", "No quota readings to estimate from")},
		} {
			if got := ledgerEvidence(c.value, c.now); got != c.want {
				t.Errorf("%q, not %q", got, c.want)
			}
		}
	})
}

// What was paid and what the figures rest on stand by each row, in the smallest
// window too, and no text runs into another.
func TestTheProofOfTheLedgerFitsTheSmallestWindow(t *testing.T) {
	total := 120.
	eachLanguage(t, func(bool) {
		v := ledgerScreen()
		v.Ledger[1].Paid = &total
		v.Ledger[1].Value.LowerBound, v.Ledger[1].Value.Used.Unassigned = true, 3
		v.Select.Subscription = "claude,opencode-go"
		tt := openAt(t, v, leastWidth, MinHeight, 1)
		checkTexts(t, "the ledger", tt, systemButtons["none"])
		texts := tt.Texts()
		for _, want := range []string{
			Say("实付 $120.00（含额外费用 $20.00） · 已用估值为实付的 2.5 倍", "Paid $120.00 (incl. $20.00 extra) · value used 2.5× that"),
			Say("按官方公布的上限预估 · 已用为官方读数", "By published limits · used is the official reading"),
		} {
			if !slices.Contains(texts, want) {
				t.Errorf("no %q in %q", want, texts)
			}
		}
	})
}

// inferredLedger has as many requests of each plan inferred as the numbers say,
// of nine.
func inferredLedger(picked Subs, unassigned ...int64) *Screen {
	v := ledgerScreen()
	v.Select.Subscription = picked
	for i, n := range unassigned {
		v.Ledger[i].Value.Used.Unassigned = n
	}
	return v
}

// What goes for the plans of all rows is said once above them, and by each row
// where they differ. A plan that the sidebar leaves out does not count.
func TestTheLedgerSaysOnceThatAllIsInferred(t *testing.T) {
	eachLanguage(t, func(bool) {
		money := Say("估值按 API 价格折算", "Estimates use API prices.")
		paid := Say("估值按 API 价格折算，实付按付款记录统计", "Estimates use API prices. Paid amounts come from your records.")
		all, part := Say("全部按工具推断归属", "All assigned by tool"), Say("33% 按工具推断归属", "33% assigned by tool")
		for name, c := range map[string]struct {
			v         *Screen
			note      string
			all, part int // rows that say so
		}{
			"every plan":          {inferredLedger("", 9, 9, 9), Say(paid+" · 订阅归属均按工具推断", paid+" All usage is assigned to plans by tool."), 0, 0},
			"every plan in sight": {inferredLedger("chatgpt,opencode-go", 9, 0, 9), Say("估值按 API 价格折算 · 订阅归属均按工具推断", "Estimates use API prices. All usage is assigned to plans by tool."), 0, 0},
			"one of them in part": {inferredLedger("", 9, 3, 9), paid, 2, 1},
			"one of them not":     {inferredLedger("chatgpt,opencode-go", 9, 9, 0), money, 1, 0},
			"none":                {inferredLedger("chatgpt,opencode-go"), money, 0, 0},
		} {
			p := openOverview(t, c.v)
			settle(t, p.Tester)
			count := func(part string) (n int) {
				for _, text := range p.Texts() {
					if strings.HasSuffix(text, " · "+part) {
						n++
					}
				}
				return n
			}
			if !p.HasExactText(c.note) || count(all) != c.all || count(part) != c.part {
				t.Errorf("%s: no %q, or not %d and %d rows, in %q", name, c.note, c.all, c.part, p.Texts())
			}
		}
	})
}

// The row keeps its basis, and its card tells of the plan as before.
func TestARowKeepsItsDetailWhereAllIsInferred(t *testing.T) {
	eachLanguage(t, func(bool) {
		p := openOverview(t, inferredLedger("", 9, 9, 9))
		settle(t, p.Tester)
		for _, want := range []string{
			Say("依据近 30 天的数据 · 已用超过预估", "Basis: Data of 30 days · used more than estimated"),
			Say("· 依据近 30 天的 2 个时段", "· Basis: 2 periods in 30 days"),
			Say("按官方公布的上限预估 · 已用为官方读数", "By published limits · used is the official reading"),
		} {
			if !p.HasExactText(want) {
				t.Errorf("no %q in %q", want, p.Texts())
			}
		}
		heard := Say("全部的请求按工具推断归属", "All of the requests were assigned by their tool")
		for _, plan := range []string{"ChatGPT", "Claude", "OpenCode Go"} {
			if row := widest(t, p.Tester, plan); !strings.Contains(row.Description, heard) {
				t.Errorf("a reader does not hear %q of %s", heard, plan)
			}
		}
		p.MoveTo(widest(t, p.Tester, "Claude").Bounds.Center())
		p.Advance(time.Second)
		if _, said, ok := shownTip(p.Tester); !ok || !slices.ContainsFunc(said, func(one spot) bool { return one.name == Say("按工具推断", "Inferred from tool") }) {
			t.Errorf("the card has %v", said)
		}
	})
}

// The longest note stands whole in the smallest window, at each zoom.
func TestTheNoteOfTheLedgerFitsTheSmallestWindow(t *testing.T) {
	eachLanguage(t, func(bool) {
		v := inferredLedger("", 9, 9, 9)
		note := ledgerNote(v.Ledger)
		whole := widest(t, openAt(t, v, 1600, 900, 1), note).Bounds.W
		zoomedWindows(func(zoom, width, height float32) {
			tt := openAt(t, v, width, height, zoom)
			checkZoomedTexts(t, "the ledger", tt, systemButtons["none"], zoom)
			if got := widest(t, tt, note).Bounds.W / zoom; got < whole-1 {
				t.Errorf("at %g the note has %.0f of %.0f: %q", zoom, got, whole, note)
			}
		})
	})
}

func TestAccountWithoutPricesHasNoShare(t *testing.T) {
	whole := 200.
	a := index.LedgerAccount{PeriodUSD: &whole, Count: 3}
	if value, more := accountValue(a); value != "—" || more != "" || accountShare(a) != nil {
		t.Errorf("unpriced %q %q %v", value, more, accountShare(a))
	}
	a.Priced = 1
	if value, more := accountValue(a); value == "—" || more != "+" {
		t.Fatal(value, more)
	}
	whole = 0
	if accountShare(a) != nil {
		t.Fatal("divided by a zero estimate")
	}
}
