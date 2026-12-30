package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func TestTheTipOfACheckNamesItsSteps(t *testing.T) {
	eachLanguage(t, func(bool) {
		tt, source := configTester(t, configScreen()), quota.Source{Client: "claude", Subscription: "claude"}
		at, ok := tt.Find(quotaWay(source))
		if !ok {
			t.Fatal(tt.Texts())
		}
		_, said := checkTip(t, "claude", tt, at, ui.Rect{W: 980, H: 665})
		text := strings.Join(said, "\n")
		for _, want := range []string{"/usage", Say("状态栏", "status line"), Say("macOS 沙箱", "macOS\u00a0sandbox"), Say("约每 4 分钟，余量低时每分钟", "~4 min, 1 min if low")} {
			if !strings.Contains(text, want) {
				t.Errorf("no %q in %q", want, said)
			}
		}
	})
	for _, d := range pnCatalog().Subscriptions {
		if d.SupportsQuota && len(checkWays[d.ID]) == 0 {
			t.Error("the check has no steps:", d.ID)
		}
		c := tipCard{}
		c.addSteps(QuotaSwitch{}, quota.Source{Subscription: d.ID})
		checkCard(t, d.ID, c, "")
	}
}

// The whole switch has the tip of its words: on its knob, and for the keyboard.
func TestTheTipOfACheckIsOnItsWholeSwitch(t *testing.T) {
	eachLanguage(t, func(bool) {
		v, asked := configScreen(), 0
		v.QuotaAction = func(...index.QuotaAction) { asked++ }
		forgetFocus(t)
		tt := configTester(t, v)
		control := func() ui.AccessInfo {
			found, ok := tt.AccessByRole(ui.RoleSwitch, "Claude")
			if !ok {
				t.Fatal(tt.Texts())
			}
			return found
		}
		how := quotaHow(QuotaSwitches(v)[1], overviewNow)
		if got := control().Description; got != how.tip {
			t.Errorf("a reader hears %q, not %q", got, how.tip)
		}
		box := control().Bounds
		knob := ui.Rect{X: box.X + box.W - pnConfigInset - pnSwitchWidth, Y: box.Y, W: pnSwitchWidth, H: box.H}
		_, onKnob := checkTip(t, "knob", tt, knob, ui.Rect{W: 980, H: 665})
		tt.MoveTo(away)
		tt.Advance(time.Second)
		if _, _, shown := shownTip(tt); shown {
			t.Error("the tip stays when the pointer leaves")
		}
		for range 20 {
			if tt.Key(0, ui.KeyTab); control().Focused {
				break
			}
		}
		tt.Advance(2 * pnSoftTime)
		_, focused, shown := shownTip(tt)
		if !control().Focused || !shown || len(focused) != len(onKnob) || !tt.HasExactText(onKnob[0]) {
			t.Errorf("the keyboard gets %v, not %q", focused, onKnob)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)
		if _, _, shown = shownTip(tt); shown || !control().Focused || asked != 0 {
			t.Errorf("Escape leaves the tip %v, the focus %v, and asks %d times", shown, control().Focused, asked)
		}
		if tt.Key(0, ui.KeySpace); asked != 1 || !control().Checked {
			t.Errorf("Space asks %d times", asked)
		}
	})
}

func TestTheTipOfACheckThatCannotBeOnIsOnItsWords(t *testing.T) {
	naming(t, acme())
	offer := acmeOffer("ext.acme.app", "me")
	offer.Available, offer.BlockedReason = false, quota.AdapterChanged
	v, _ := settingsOf(offeredReport(offer))
	how, tt := switchOf(v, "ext.acme.pro").blockedText(), configTester(t, v)
	words, _ := tt.Find(how.text)
	_, said := checkTip(t, "blocked", tt, words, ui.Rect{W: 980, H: 665})
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "艾克米专业版"); ok || strings.Join(said, "\n") != how.tip {
		t.Errorf("a switch: %v, and it says %q, not %q", ok, said, how.tip)
	}
}

// No step leaves a word alone on a line: a Chinese one has a line of its own, and
// an English one two at most.
func TestTheStepsOfACheckFitTheirLines(t *testing.T) {
	eachLanguage(t, func(en bool) {
		for sub := range checkWays {
			c := quotaCard(QuotaSwitch{Sub: sub, offer: []quota.Source{{Subscription: sub}}}, overviewNow)
			for _, l := range c.lines() {
				fit := tipFits[0]
				lines := l.height(fit, c.width-2*tipPadX) / fit.text
				if lines > 2 || lines > 1 && !en {
					t.Errorf("%s: %q takes %v lines", sub, l.lead+l.text, lines)
				}
			}
		}
	})
}

// However much an adapter says of itself, all of it is there, and below it that
// it asks online and how often.
func TestTheLongestTextOfAnAdapterIsWhole(t *testing.T) {
	const most = 400 // letters that the catalog takes
	naming(t, acme())
	offer := acmeOffer("ext.acme.app", "me")
	c := tipCard{width: checkCardWide}
	c.addSteps(QuotaSwitch{adapters: []index.QuotaOfferView{offer}}, offer.Source())
	c.width = checkCardFull
	c.parts = append([][]tipLine{{tipNote(strings.Repeat("额", most))}}, c.parts...)
	w, h := MinWindowSize("darwin", 1)
	room := float32(h)/2 - pnConfigRow
	if got := c.within(room); got.height() > room || len(got.lines()) != len(c.lines()) {
		t.Errorf("%v high in %v of a window of %d by %d: %q", got.height(), room, w, h, cardTexts(got))
	}
}

func TestTheTipOfACheckKeepsItsTimesAndItsRemedy(t *testing.T) {
	const times = "上次读取 12 月 21 日 10:15\n下次查询 今天 16:19"
	read, next := overviewNow.Add(-30*time.Hour), overviewNow.Add(4*time.Minute)
	for _, c := range []struct {
		state       quota.State
		first, last string
	}{
		{quota.State{Code: "ok", LastSuccess: read, Next: next}, times, times},
		{quota.State{Code: "claude_cache_stale", LastSuccess: read, Next: next}, "优先本机：读取最新状态栏", "余量低时每分钟\n" + times},
		{quota.State{Code: "account_changed", RetryAt: next}, "关闭后重新开启，即可查询当前登录的账号\n", "下次查询 今天 16:19"},
		{quota.State{Code: "credential_changed"}, "关闭后重新开启，即可使用新密钥，旧密钥的额度数据将被清除", ""},
		{quota.State{Code: "unauthorized"}, "", ""},
	} {
		c.state.Source, c.state.Enabled = quota.Source{Client: "claude", Profile: "p", Subscription: "claude"}, true
		one := QuotaSwitch{Sub: "claude", On: []quota.State{c.state}}
		how, card := quotaHow(one, overviewNow), quotaCard(one, overviewNow)
		if got := cardTexts(card); !strings.HasPrefix(got, c.first) || !strings.HasSuffix(got, c.last) || (got == "") != (how.tip == "") {
			t.Errorf("%s: %q", c.state.Code, got)
		}
		checkCard(t, c.state.Code, card, "")
	}
}

func TestTheTipOfAnAdapterSaysWhomItAsks(t *testing.T) {
	naming(t, acme())
	for _, local := range []bool{false, true} {
		offer := acmeOffer("ext.acme.app", "me")
		offer.LocalOnly = local
		one := QuotaSwitch{Sub: offer.Subscription, offer: []quota.Source{offer.Source()}, adapters: []index.QuotaOfferView{offer}}
		card := quotaCard(one, overviewNow)
		if got := cardTexts(card); strings.Contains(got, "4 分钟") == local || strings.Contains(got, "无需联网") != local || !strings.Contains(got, "适配器 acme") {
			t.Errorf("local %v: %q", local, got)
		}
		checkCard(t, "acme", card, "")
	}
}
