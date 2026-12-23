package pages

import (
	"strings"
)

// quotaMessage says in words what a query of a quota came to, and what the
// reader can do about it.
func quotaMessage(client, code string) string {
	if client == "opencode" && code == "unauthorized" {
		code = "invalid_key"
	}
	for _, message := range quotaMessages {
		if message.key == code {
			return strings.ReplaceAll(message.name.String(), "{tool}", pnClientName(client))
		}
	}
	return Say("暂时读不到额度", "The quota cannot be read for now")
}

// Each code of a query, and what it says to the reader.
var quotaMessages = []named{
	{"", words{"未开启", "Off"}},
	{"ok", words{"已更新", "Up to date"}},
	{"local", words{"已读本机日志", "Read from local logs"}},
	{"pending", words{"正在读取…", "Reading…"}},
	{"disabled", words{"已关闭", "Off"}},
	{"refresh_disabled", words{"已关闭", "Off"}},
	{"history_unavailable", words{"无法读取桌面历史", "The desktop history cannot be read"}},
	{"network_error", words{"网络连接失败", "No network connection"}},
	{"partial_response", words{"只返回了部分窗口", "Only some windows came back"}},
	{"missing_key", words{"环境变量里没有 Go 密钥", "No Go key in the environment"}},
	{"invalid_key", words{"Go 密钥失效，请重新登录 OpenCode Go", "The Go key fails: sign in to OpenCode Go again"}},
	{"go_snapshot_unavailable", words{"暂时无法读取 OpenCode 数据库", "The OpenCode database cannot be read now"}},
	{"go_active_unavailable", words{"先在 OpenCode 里登录 Go", "Sign in to Go in OpenCode first"}},
	{"go_login_missing", words{"先在 OpenCode 里登录 Go", "Sign in to Go in OpenCode first"}},
	{"duplicate_credential", words{"同一密钥已在查询", "The same key is already in use"}},
	{"credential_changed", words{"Go 密钥换过了，请关掉再打开", "New Go key: turn it off and on"}},
	{"relay_missing", words{"状态栏还没接到 Tokenbit", "The status line is not connected yet"}},
	{"relay_stale", words{"等 Claude Code 的下一次回答", "Waiting for the next answer of Claude Code"}},
	{"relay_invalid", words{"状态栏转发的内容有误", "The status line sent something wrong"}},
	{"relay_scope_mismatch", words{"状态栏转发的内容有误", "The status line sent something wrong"}},
	{"account_changed", words{"账号换过了，请关掉再打开", "Another account: turn it off and on"}},
	{"account_mismatch", words{"账号换过了，请关掉再打开", "Another account: turn it off and on"}},
	{"identity_unavailable", words{"无法核对账号", "The account cannot be checked"}},
	{"profile_mismatch", words{"无法核对账号", "The account cannot be checked"}},
	{"unsupported_platform", macOnly},
	{"profile_inactive", words{"来源已停用或目录变了", "The source is off or its folder moved"}},
	{"auth_unavailable", words{"登录失效，请打开一次 {tool}", "Login expired: open {tool} once"}},
	{"unauthorized", words{"登录失效，请打开一次 {tool}", "Login expired: open {tool} once"}},
	{"usage_unavailable", words{"请更新 {tool}", "Update {tool} first"}},
	{"provider_unavailable", words{"{tool} 没有响应", "{tool} does not respond"}},
	{"client_missing", words{"没有找到 {tool}", "{tool} not found"}},
	{"unsupported_protocol", words{"请更新 {tool}", "Update {tool} first"}},
	{"rate_limited", words{"查询太频繁，稍后再试", "Too many checks, the next one waits"}},
	{"no_windows", words{"没有返回额度窗口", "No quota window came back"}},
	{"not_entitled", words{"账号没有访问权限", "The account has no access"}},
	{"timeout", words{"查询超时", "The check timed out"}},
	{"canceled", words{"查询中断了", "The check was interrupted"}},
	{"invalid_response", words{"返回的内容无法识别", "The answer cannot be understood"}},
	{"provider_error", words{"{tool} 没有答上来，稍后再查", "{tool} had no answer, checking again later"}},
	{"unsupported_source", words{"不支持查询这个来源", "This source cannot be checked"}},
	{"invalid_key_env", words{"环境变量的名称不对", "The environment variable name is wrong"}},
}

var macOnly = words{"只有 macOS 能查询", "Only macOS can check it"}
