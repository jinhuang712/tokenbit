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
	return Say("暂时无法获取额度", "The quota cannot be read for now")
}

// Each code of a query, and what it says to the reader.
var quotaMessages = []named{
	{"", words{"未开启", "Off"}},
	{"ok", words{"已更新", "Up to date"}},
	{"local", words{"已读取本地日志", "Read from local logs"}},
	{"pending", words{"正在读取…", "Reading…"}},
	{"disabled", words{"已关闭", "Off"}},
	{"refresh_disabled", words{"已关闭", "Off"}},
	{"history_unavailable", words{"无法读取桌面应用的历史记录", "The desktop history cannot be read"}},
	{"network_error", words{"网络连接失败", "No network connection"}},
	{"partial_response", words{"仅返回了部分额度", "Only some windows came back"}},
	{"missing_key", words{"环境变量中没有 Go 密钥", "No Go key in the environment"}},
	{"invalid_key", words{"Go 密钥已失效，请重新登录 OpenCode Go", "The Go key fails: sign in to OpenCode Go again"}},
	{"go_snapshot_unavailable", words{"暂时无法读取 OpenCode 数据库", "The OpenCode database cannot be read now"}},
	{"go_active_unavailable", words{"请先在 OpenCode 中登录 Go", "Sign in to Go in OpenCode first"}},
	{"go_login_missing", words{"请先在 OpenCode 中登录 Go", "Sign in to Go in OpenCode first"}},
	{"duplicate_credential", words{"该密钥已在使用", "The same key is already in use"}},
	{"credential_changed", words{"Go 密钥已更换，请重新授权", "New Go key: approve it again"}},
	{"relay_missing", words{"状态栏尚未接入 Tokenbit", "The status line is not connected yet"}},
	{"relay_stale", words{"等待 Claude Code 的下一次回复", "Waiting for the next answer of Claude Code"}},
	{"claude_cache_stale", words{"在 Claude Code 中打开 /usage 更新额度", "Open /usage in Claude Code to refresh"}},
	{"relay_invalid", words{"状态栏转发的数据有误", "The status line sent something wrong"}},
	{"relay_scope_mismatch", words{"状态栏转发的数据有误", "The status line sent something wrong"}},
	{"account_changed", words{"账号已切换，请重新授权", "Another account: approve it again"}},
	{"account_mismatch", words{"账号已切换，请重新授权", "Another account: approve it again"}},
	{"identity_unavailable", words{"无法核对账号", "The account cannot be checked"}},
	{"profile_mismatch", words{"无法核对账号", "The account cannot be checked"}},
	{"unsupported_platform", macOnly},
	{"profile_inactive", words{"数据来源已停用或目录已变更", "The source is off or its folder moved"}},
	{"auth_unavailable", words{"登录已失效，请打开一次 {tool}", "Login expired: open {tool} once"}},
	{"unauthorized", words{"登录已失效，请打开一次 {tool}", "Login expired: open {tool} once"}},
	{"usage_unavailable", words{"请更新 {tool}", "Update {tool} first"}},
	{"provider_unavailable", words{"{tool} 无响应", "{tool} does not respond"}},
	{"client_missing", words{"未找到 {tool}", "{tool} not found"}},
	{"unsupported_protocol", words{"请更新 {tool}", "Update {tool} first"}},
	{"rate_limited", words{"查询过于频繁，稍后重试", "Too many checks, the next one waits"}},
	{"no_windows", words{"未返回额度信息", "No quota window came back"}},
	{"not_entitled", words{"该账号没有访问权限", "The account has no access"}},
	{"timeout", words{"查询超时", "The check timed out"}},
	{"canceled", words{"查询已中断", "The check was interrupted"}},
	{"invalid_response", words{"返回的数据无法识别", "The answer cannot be understood"}},
	{"provider_error", words{"{tool} 未返回结果，稍后重试", "{tool} had no answer, checking again later"}},
	{"unsupported_source", words{"不支持查询此数据来源", "This source cannot be checked"}},
	{"invalid_key_env", words{"环境变量的名称有误", "The environment variable name is wrong"}},
}

var macOnly = words{"仅支持在 macOS 上查询", "Only macOS can check it"}
