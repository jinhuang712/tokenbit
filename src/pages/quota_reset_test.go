package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestOnlyFullyResetAccountsShareOneReadTime(t *testing.T) {
	short := stale(left("claude", "claude", "one", 300, 81), 6*time.Hour)
	long := stale(left("claude", "claude", "one", 10080, 37), 9*24*time.Hour)
	v := figuredScreen([]Allowance{short, long})
	a := pnAccounts(v)[0]
	if !a.allReset() || a.rowHeight() >= pnQuotaRow {
		t.Fatal("two reset windows still reserve a full row")
	}
	eachLanguage(t, func(bool) {
		for _, sub := range []Subs{"", "claude"} {
			v.Select.Subscription = sub
			p := openAt(t, v, WindowWidth, 1400, 1)
			if !p.HasExactText(Say("·  6 小时前读取", "·  read 6h ago")) || p.HasExactText(short.Length) || p.HasExactText(long.Length) {
				t.Errorf("did not combine %s: %q", sub, p.Texts())
			}
			if !slices.ContainsFunc(p.AccessAll(), func(n ui.AccessInfo) bool {
				return strings.Contains(n.Description, tipRead(short.AsOf, v.Now)) && strings.Contains(n.Description, tipRead(long.AsOf, v.Now))
			}) {
				t.Errorf("the exact read times are missing for %q", sub)
			}
			checkTexts(t, "all reset", p, ui.TitleBar{})
		}
	})
	a.readings = []quotaReading{{}}
	if a.allReset() {
		t.Error("a balance would disappear behind the expired windows")
	}
}

func TestResetCardGroupsOnlyWindowsReadTogether(t *testing.T) {
	a := pnAccount{windows: pairs()[:2]}
	for _, split := range []string{"", "time", "source", "pool"} {
		other := a.windows[1]
		switch split {
		case "time":
			other.AsOf = other.AsOf.Add(-time.Minute)
		case "source":
			other.Origin = "Other"
		case "pool":
			other.Pool = "another"
		}
		account := pnAccount{windows: []Allowance{a.windows[0], other}}
		tip := pnResetCard(account, overviewNow)
		if grouped := strings.Contains(tip.about, "5h / 7d"); grouped != (split == "") || !strings.Contains(tip.about, "7d") {
			t.Errorf("split by %q: %s", split, tip.about)
		}
	}
}
