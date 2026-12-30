package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/quota"
)

func checksScreen(refreshing bool) *Screen {
	claude := quota.Source{Client: "claude", Profile: "p", Subscription: "claude", Account: "claude-p"}
	off := failing(goCheck(quota.OpenCodeLogin), "unauthorized")
	off.Enabled, off.LastSuccess = false, overviewNow
	return &Screen{Now: overviewNow, Refreshing: refreshing, Refresh: func() {}, Days: overviewDays(), Quota: []quota.State{
		{Source: codexCheck("p", codexAccount), Enabled: true, Code: "ok", LastSuccess: overviewNow.Add(-2 * time.Minute)},
		failing(codexCheck("q", codexOther), "timeout"), failing(codexCheck("r", "x"), "network_error"),
		failing(claude, "relay_stale"), off,
	}}
}

const checksCame = "最近读取额度 16:13\n查询未成功：ChatGPT ×2\n等待工具更新：Claude"

// The end of a refresh is no success: the tip goes by the readings that came back,
// and names the plans without one. A check that is off counts for nothing.
func TestTheButtonSaysWhatTheLastChecksCameTo(t *testing.T) {
	h := openHead(t)
	says := func(want string) {
		t.Helper()
		if a, ok := h.AccessByRole(ui.RoleButton, "刷新"); !ok || a.Description != want {
			t.Errorf("it says %q, not %q", a.Description, want)
		}
	}
	h.gate.Arrive(checksScreen(true))
	h.Frame()
	says("正在刷新…\n" + checksCame)
	h.gate.Arrive(checksScreen(false))
	h.Frame()
	says("刷新本机用量与额度\n" + checksCame)
	h.tell(Selection{}, 1, false)
	says("刷新本机用量与额度")
}

func TestAPartOfAReadingIsNoWholeOne(t *testing.T) {
	v := checksScreen(false)
	v.Quota = v.Quota[:2]
	v.Quota[1].Code = "partial_response"
	if got := refreshFactsOf(v).lines(overviewNow); got != "最近读取额度 16:13\n仅返回部分额度：ChatGPT" {
		t.Errorf("%q", got)
	}
}

// A forecast belongs to its quota row. Refresh details remain available
// from the button without adding a permanent status line to the sidebar.
func TestQuotaDetailsStayOutOfTheHeaderAndSidebar(t *testing.T) {
	forgetScroll(t)
	eachLanguage(t, func(bool) {
		w := atRisk(left("codex", "chatgpt", "work", 300, 17), time.Hour, 3*time.Hour)
		v := figuredScreen([]Allowance{w})
		checks := checksScreen(false)
		v.Refresh, v.Quota = checks.Refresh, checks.Quota
		tt := openAt(t, v, WindowWidth, WindowHeight, 1)
		for _, part := range tt.AccessAll() {
			if part.Role == ui.RoleButton && strings.Contains(part.Name, Say("定位到额度", "Show quota")) {
				t.Errorf("extra quota action %q", part.Name)
			}
			if part.Role == ui.RoleText && part.Bounds.Y < Band && strings.Contains(part.Name, "17:15") {
				t.Errorf("forecast above the chart: %q", part.Name)
			}
		}
		if tt.HasExactText(Say("额度 16:13", "Quota 16:13")) || tt.HasExactText(Say("2 项异常", "2 issues")) {
			t.Errorf("permanent refresh status: %q", tt.Texts())
		}
		if b, ok := tt.AccessByRole(ui.RoleButton, Say("刷新", "Refresh")); !ok || !strings.Contains(b.Description, "16:13") {
			t.Error("refresh lost its reading time", b)
		}
		if !tt.HasExactText(Say("用完", "runs out")) || !tt.HasExactText(Say("重置", "resets today")) {
			t.Errorf("missing forecast or reset in row: %q", tt.Texts())
		}
	})
}
