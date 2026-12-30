package pages

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

func readingAt(kind meter.ObservationKind) index.ObservationView {
	return index.ObservationView{
		Kind: kind, Adapter: "acme", Client: "ext.acme.app", Account: "me", Subscription: "ext.acme.pro", Pool: "main", Origin: "adapter:acme",
		AsOf: overviewNow.Add(-3 * time.Minute),
	}
}

func balanceOf(left float64, currency string) index.ObservationView {
	o := readingAt(meter.ObservationBalance)
	o.RemainingAmount, o.Currency = &left, currency
	return o
}

func budgetOf(used, limit float64) index.ObservationView {
	o := readingAt(meter.ObservationBudget)
	o.UsedAmount, o.LimitAmount, o.UsedPercent, o.Currency = &used, &limit, new(used/limit*100), "USD"
	o.Reset = overviewNow.Add(26 * time.Hour)
	return o
}

func inventoryOf(count int, expiries ...time.Time) index.ObservationView {
	o := readingAt(meter.ObservationInventory)
	o.Available, o.ResetType, o.Expiries = &count, "weekly", expiries
	return o
}

func TestMoneyIsWrittenInItsCurrency(t *testing.T) {
	for _, c := range []struct {
		v          float64
		currency   string
		text, unit string
	}{
		{12.4, "USD", "$12.40", ""}, {86.5, "CNY", "¥86.50", ""}, {1250, "CREDITS", "1,250", "CREDITS"}, {.5, "CREDITS", "0.5", "CREDITS"},
		{0, "USD", "$0.00", ""}, {.001, "USD", "<$0.01", ""}, {9999.999, "EUR", "€10,000.00", ""}, {12345.6, "USD", "$12,346", ""},
		{7, "CHF", "7.00", "CHF"}, {1200, "JPY", "JP¥1,200.00", ""}, {123_456_789, "TOKENS", "123.5M", "TOKENS"}, {1e300, "USD", "$1.0e+300", ""},
	} {
		if text, unit := moneyText(c.v, c.currency); text != c.text || unit != c.unit {
			t.Errorf("%v %s: %q %q", c.v, c.currency, text, unit)
		}
	}
}

func TestAReadingSaysWhatIsLeft(t *testing.T) {
	naming(t, acme())
	topped, credits := balanceOf(12.4, "USD"), balanceOf(1250, "CREDITS")
	topped.TotalAmount, credits.TotalAmount, credits.Label = new(50.), new(5000.), "Top-ups"
	spent := budgetOf(95, 100)
	over := budgetOf(130, 100)
	ended := budgetOf(32, 100)
	ended.Reset = overviewNow.Add(-time.Minute)
	resets := inventoryOf(3, overviewNow.Add(80*time.Hour), overviewNow.Add(90*time.Minute))
	resets.Pool = "earned"
	old := balanceOf(0, "CNY")
	old.Stale, old.Reason = true, "adapter_disabled"
	for name, c := range map[string]struct {
		o                         index.ObservationView
		title, figure, more, next string
		left                      float64
		known, risk, ended        bool
	}{
		"a balance":        {balanceOf(12.4, "USD"), "余额", "$12.40", "", "", 100, false, false, false},
		"a part of it":     {topped, "余额", "$12.40", " / $50", "", 24.8, true, false, false},
		"credits":          {credits, "Top-ups", "1,250", " / 5,000 CREDITS", "", 25, true, false, false},
		"a budget":         {spent, "预算", "$95.00", " / $100", "明天 18:15重置", 5, true, true, false},
		"beyond a budget":  {over, "预算", "$130.00", " / $100", "明天 18:15重置", 0, true, true, false},
		"it started again": {ended, "预算", "—", " / $100", "", 0, true, false, true},
		"earned resets":    {resets, "earned", "3", " 次可用", "1 小时 30 分后到期", 100, false, false, false},
		"nothing expires":  {inventoryOf(1), "重置机会", "1", " 次可用", "", 100, false, false, false},
		"an old balance":   {old, "余额", "¥0.00", "", "", 0, true, false, false},
	} {
		r := newReading(c.o, overviewNow)
		figure, more := r.figure()
		_, known := shareLeft(c.o)
		if r.title() != c.title || figure != c.figure || more != c.more || r.next(overviewNow).String() != c.next {
			t.Errorf("%s: %q %q %q %q", name, r.title(), figure, more, r.next(overviewNow))
		}
		if l := r.limit; fmt.Sprintf("%.1f", *l.Remaining) != fmt.Sprintf("%.1f", c.left) || known != c.known || l.Risk != c.risk || l.Ended != c.ended {
			t.Errorf("%s: %+v, %.1f left", name, l, *l.Remaining)
		}
	}
	if got := newReading(topped, overviewNow).about(overviewNow); got != "余额 $12.40 / $50，3 分钟前读取" {
		t.Errorf("%q", got)
	}
	if got := newReading(spent, overviewNow).tip(overviewNow); got != "预算 · 剩余 5% · 艾克米终端 · 今天 16:12 读取" {
		t.Errorf("%q", got)
	}
	if got := newReading(old, overviewNow).tip(overviewNow); got != "余额 · 剩余 0% · 艾克米终端 · 今天 16:12 读取 · 适配器已停用" {
		t.Errorf("%q", got)
	}
}

// A share or a count is never made up, whatever is missing from a reading.
func TestAReadingWithoutFiguresShowsNone(t *testing.T) {
	for _, kind := range []meter.ObservationKind{meter.ObservationBalance, meter.ObservationBudget, meter.ObservationInventory} {
		r := newReading(readingAt(kind), overviewNow)
		if figure, _ := r.figure(); figure != "—" || r.limit.Risk {
			t.Errorf("%s: %q %+v", kind, figure, r.limit)
		}
	}
}

func TestReadingsStandBesideTheWindows(t *testing.T) {
	windows := func(n int) []Allowance { return make([]Allowance, n) }
	read := func(list ...index.ObservationView) (out []quotaReading) {
		for _, o := range list {
			out = append(out, newReading(o, overviewNow))
		}
		return out
	}
	money, count := balanceOf(1, "USD"), inventoryOf(1)
	for name, c := range map[string]struct {
		a       pnAccount
		lines   []int
		columns int
	}{
		"windows alone":     {pnAccount{windows: windows(5)}, []int{5}, 5},
		"money alone":       {pnAccount{readings: read(money)}, []int{1}, 2},
		"a line that fits":  {pnAccount{windows: windows(2), readings: read(money)}, []int{3}, 4},
		"one too many":      {pnAccount{windows: windows(2), readings: read(money, budgetOf(1, 2), count)}, []int{3, 2}, 4},
		"after a full line": {pnAccount{windows: windows(4), readings: read(count)}, []int{4, 1}, 4},
	} {
		var lines []int
		for _, line := range c.a.cellLines() {
			lines = append(lines, len(line))
		}
		if !slices.Equal(lines, c.lines) || c.a.columns() != c.columns {
			t.Errorf("%s: %v in %d columns", name, lines, c.a.columns())
		}
	}
}

func TestAccountsWithReadingsAreOrderedToo(t *testing.T) {
	stale := balanceOf(5, "USD")
	stale.Account, stale.Stale, stale.AsOf = "gone", true, overviewNow.Add(-30*time.Hour)
	tight := budgetOf(96, 100)
	tight.Account = "short"
	other := balanceOf(1, "USD")
	other.Subscription = "ext.acme.other"
	v := &Screen{
		Now: overviewNow, Windows: []Allowance{left("ext.acme.app", "ext.acme.pro", "me", 300, 40), left("codex", "chatgpt", "a", 300, 60)},
		Observations: []index.ObservationView{balanceOf(12, "USD"), stale, tight, other},
	}
	var got []string
	for _, a := range pnAccounts(v) {
		got = append(got, fmt.Sprint(a.id, len(a.windows), len(a.readings), a.old()))
	}
	if want := []string{"short0 1 false", "me1 1 false", "a1 0 false", "me0 1 false", "gone0 1 true"}; !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if n := len(glanceAccounts(pnAccounts(v), overviewNow)); n != 4 {
		t.Error("the panel leaves out what was read over a day ago, and nothing else:", n)
	}
	v.Select.Subscription = "ext.acme.other"
	if got := pnAccounts(v); len(got) != 1 || got[0].sub != "ext.acme.other" {
		t.Fatal(got)
	}
	v.Select.Subscription = Subs("").With("ext.acme.other", "chatgpt")
	if got := pnAccounts(v); len(got) != 2 || got[0].sub != "chatgpt" || got[1].sub != "ext.acme.other" {
		t.Fatal("two picks at once show", got)
	}
	v.Select.Subscription = ""
	risky := map[string]bool{}
	for _, it := range pnSubs(v) {
		risky[it.sub] = it.risk
	}
	if len(risky) != 3 || !risky["ext.acme.pro"] || risky["ext.acme.other"] || risky["chatgpt"] {
		t.Error("the sidebar points at", risky)
	}
}

// On every page the figures keep to their columns, in both languages, and also
// when an adapter gives long names and large amounts.
func TestReadingsKeepToTheirColumns(t *testing.T) {
	naming(t, acme())
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	large, long := balanceOf(9_999_999.99, "CREDITS"), balanceOf(1250, "PLATFORMUNIT")
	large.TotalAmount, large.Pool, large.Label = new(9_999_999.99), "large", "An unusually long name for a pool of credits"
	long.TotalAmount, long.Pool = new(98_765_432.), "long"
	windows := []Allowance{left("ext.acme.app", "ext.acme.pro", "me", 300, 40), left("ext.acme.app", "ext.acme.pro", "me", 10080, 70)}
	for _, english := range []bool{false, true} {
		inEnglish.Store(english)
		for _, sub := range []string{"", "ext.acme.pro"} {
			v := &Screen{
				Catalog: acme(), Select: Selection{Subscription: Subs(sub)}, Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Windows: windows,
				Observations: []index.ObservationView{large, long, budgetOf(12_345.67, 20_000), inventoryOf(3, overviewNow.Add(100*time.Hour))},
			}
			checkSmallest(t, fmt.Sprintf("the readings, English %v, plan %q", english, sub), v)
			tt := ui.NewTesterWith(func() { Glance(v, "", func() {}) }, GlanceWidth, 520, ui.TesterOptions{Now: overviewNow})
			settle(t, tt)
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleText && a.Bounds.X+a.Bounds.W > GlanceWidth-glancePad+1 {
					t.Errorf("%q runs out of the panel", a.Name)
				}
			}
			tt.Close()
		}
	}
}

// An account that no window names has its number like any other, on every page.
func TestAccountsOfReadingsAreNumbered(t *testing.T) {
	naming(t, acme())
	one, two := balanceOf(12, "USD"), balanceOf(3, "USD")
	two.Account = "you"
	v := &Screen{Now: overviewNow, Observations: []index.ObservationView{one, two}, Windows: []Allowance{left("ext.acme.app", "ext.acme.pro", "he", 300, 40)}}
	names := map[string]string{}
	for _, a := range pnAccounts(v) {
		names[a.id] = a.name
	}
	if len(names) != 3 || names["he"] != "1" || names["me"] != "2" || names["you"] != "3" {
		t.Error(names)
	}
	if got := v.accountNames("ext.acme.pro").of("you"); got != "账号 3" {
		t.Error("another page calls it", got)
	}
}

// What stands in a narrow column leaves out the date within a week, as a window
// does, and its tip has the whole of it.
func TestAReadingSaysTheWholeDateInItsTip(t *testing.T) {
	naming(t, acme())
	r := newReading(inventoryOf(1, overviewNow.Add(80*time.Hour)), overviewNow)
	whole := r.next(overviewNow)
	if whole.date == "" || whole.short().date != "" {
		t.Fatalf("%+v", whole)
	}
	if tip := r.tip(overviewNow); !strings.Contains(tip, whole.String()) {
		t.Errorf("%q does not say %q", tip, whole)
	}
}

// Money takes two of the columns that the windows of the other rows stand in.
func TestReadingsStandInTheColumnsOfTheWindows(t *testing.T) {
	naming(t, acme())
	money := pnAccount{readings: []quotaReading{newReading(balanceOf(12, "USD"), overviewNow)}}
	pair := pnAccount{windows: make([]Allowance, 2)}
	if got := pnQuotaColumns([]pnAccount{money, pair}); len(got) != 3 || got[0] != pnFigureMidShare {
		t.Error("a balance alone moves the windows away from the figures above", got)
	}
	pair.readings = money.readings
	if got := pnQuotaColumns([]pnAccount{pair}); !slices.Equal(got, []float32{1, 1, 1, 1}) {
		t.Error(got)
	}
	v := figuredScreen([]Allowance{left("ext.acme.app", "ext.acme.pro", "me", 300, 40), left("ext.acme.app", "ext.acme.pro", "me", 10080, 70)})
	v.Catalog, v.Observations = acme(), []index.ObservationView{inventoryOf(3), balanceOf(12, "USD")}
	v.Observations[1].Account = "you"
	eachQuotaWidth(t, v, func(at string, tt *ui.Tester, width float32) {
		gutter := pnGutter(width, pnPageMax)
		start := pnSideWidth + gutter + pnLeadWidth
		step := (width - gutter - start) / pnQuotaCells
		for i, r := range []quotaReading{newReading(v.Observations[0], v.Now), newReading(v.Observations[1], v.Now)} {
			want := start + float32(2-2*i)*step // behind the two windows, and first in a row of its own
			if got, ok := tt.AccessNamed(r.about(v.Now)); !ok || !nearPt(got.Bounds.X, want) {
				t.Errorf("%s: reading %d is at %v, not %v", at, i, got.Bounds.X, want)
			}
		}
	})
}
