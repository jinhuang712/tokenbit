package main

import "runtime"

// quotaMessage says in words what a query of a quota came to.
func quotaMessage(code string) string {
	for _, message := range quotaMessages {
		if message.key == code {
			return message.name.String()
		}
	}
	return say("暂时读不到额度", "The quota cannot be read for now")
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
	{"missing_key", words{"缺少有效的 Go 密钥", "No valid Go key"}},
	{"invalid_key", words{"缺少有效的 Go 密钥", "No valid Go key"}},
	{"go_snapshot_unavailable", words{"暂时无法读取 OpenCode 数据库", "The OpenCode database cannot be read now"}},
	{"go_active_unavailable", words{"OpenCode 没有选中 Go 连接", "OpenCode has no Go connection selected"}},
	{"go_login_missing", words{"OpenCode 没有保存 Go 密钥", "OpenCode has no Go key saved"}},
	{"duplicate_credential", words{"同一密钥已在查询", "The same key is already in use"}},
	{"credential_changed", words{"Go 密钥换过了", "The Go key has changed"}},
	{"relay_missing", words{"等待 Claude 状态栏", "Waiting for the Claude status line"}},
	{"relay_stale", words{"等待新的状态栏读数", "Waiting for a new status line reading"}},
	{"relay_invalid", words{"状态栏转发的内容有误", "The status line sent something wrong"}},
	{"relay_scope_mismatch", words{"状态栏转发的内容有误", "The status line sent something wrong"}},
	{"account_changed", words{"登录的账号换过了", "Another account is signed in"}},
	{"account_mismatch", words{"登录的账号换过了", "Another account is signed in"}},
	{"identity_unavailable", words{"无法核对账号", "The account cannot be checked"}},
	{"profile_mismatch", words{"无法核对账号", "The account cannot be checked"}},
	{"unsupported_platform", macOnly},
	{"profile_inactive", words{"来源已停用或目录变了", "The source is off or its folder moved"}},
	{"auth_unavailable", words{"登录已失效", "The login has expired"}},
	{"unauthorized", words{"登录已失效", "The login has expired"}},
	{"usage_unavailable", words{"客户端没有返回额度", "The client sent no quota"}},
	{"provider_unavailable", words{"客户端没有响应", "The client does not respond"}},
	{"unsupported_protocol", words{"客户端版本不支持", "This client version is not supported"}},
	{"rate_limited", words{"查询太频繁，稍后再试", "Too many checks, the next one waits"}},
	{"no_windows", words{"没有返回额度窗口", "No quota window came back"}},
	{"not_entitled", words{"账号没有访问权限", "The account has no access"}},
	{"timeout", words{"查询超时", "The check timed out"}},
	{"canceled", words{"查询中断了", "The check was interrupted"}},
	{"invalid_response", words{"返回的内容无法识别", "The answer cannot be understood"}},
	{"provider_error", words{"客户端报告了错误", "The client reported an error"}},
	{"unsupported_source", words{"不支持查询这个来源", "This source cannot be checked"}},
	{"invalid_key_env", words{"环境变量的名称不对", "The environment variable name is wrong"}},
}

var macOnly = words{"只有 macOS 能查询", "Only macOS can check it"}

func quotaEmptyStatus(sub string) string {
	switch sub {
	case "claude":
		return say("等待 Claude 桌面用量记录", "Waiting for usage records of Claude desktop")
	case "chatgpt":
		return say("等待 Codex 用量记录", "Waiting for usage records of Codex")
	case "google-ai-ultra":
		if runtime.GOOS != "darwin" {
			return macOnly.String()
		}
	}
	return say("暂无本机额度记录", "No quota on record yet")
}
