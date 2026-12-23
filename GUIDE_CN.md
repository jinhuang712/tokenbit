# Tokenbit 使用指南

[English](GUIDE.md) · [回到 README](README_CN.md)

## 五个页面

| 页面 | 回答什么 |
|---|---|
| 总览 | 还剩多少，所选时间里用了多少 |
| 模型分析 | 哪些模型在干活，花了多少，输出多快 |
| 周期账本 | 每份订阅按 API 价格值多少，用掉了多少 |
| 报告 | 两周之间变了什么 |
| 配置 | 查询哪些订阅，要哪些通知，是否开机启动 |

点侧栏里的订阅，前四页都只看这份订阅，再点一次看全部。上方的时间栏选时间：日历图标打开常用范围，起点和终点各有一个日历。也可以在图上点一天，或拖过几天。

在 Mac 上关闭窗口以后，Tokenbit 留在菜单栏继续读取。点图标打开小面板，看全部余量，右键点它可以退出。在 Windows 上，关闭窗口就是退出。没有后台服务。

窗口没有标题条，按住顶端或侧栏的空白处就能拖动。系统设置了减少动态效果时，图表不动。

## 额度

一个方块代表额度的 4%。下面的时间是重置时间。琥珀色表示可能在重置前用完，按两个速度里较慢的一个估算：窗口开始至今的平均速度，和最近七分之一个窗口的平均速度。通知默认打开，每个窗口只提醒一次。

一次读数有效 15 分钟。过期以后 Tokenbit 把它显示成旧读数，写出多久以前读到，不会猜额度已经恢复。

「配置」里每份订阅有一个开关，默认全部关闭。打开之前不联网。打开以后大约每四分钟查一次，剩余不到 10% 或快要重置时每分钟查一次。出错后逐渐延长间隔，最长 15 分钟。

### Codex

Codex 的日志里有额度读数，Tokenbit 优先用它。打开开关后，macOS 还会通过 Codex 的 [app server](https://developers.openai.com/codex/app-server)，用它的登录查询。只存在系统钥匙串里的登录暂不支持。换登录以后，把开关关掉再打开。

### Claude Code

Claude Code 没有查询额度的命令，只把额度告诉状态栏。所以需要下面任意一种：

- **[claude-super-statusline](https://github.com/jinhuang712/claude-code-super-statusline)** 会把读数留在本机。在「配置」里打开 Claude，Tokenbit 就读这些读数，不联网。
- **你自己的[状态栏脚本](https://code.claude.com/docs/en/statusline)** 可以把收到的 JSON 也送给下面的命令。先在「配置」里打开 Claude，两个值就在 `tokenbit discover` 的 `quota_refresh` 里。

```sh
tokenbit claude-statusline --profile PROFILE --account ACCOUNT
```

只有在使用 Claude Code 的时候才有新读数。Claude 桌面应用的历史也会读取，单独列出，因为它没有写明登录和重置时间。

### Google AI Ultra

打开开关后，macOS 用 Antigravity 命令行的登录运行 [`agy usage --json`](https://antigravity.google/docs/cli/commands/usage/)。Gemini 和 Claude/GPT 的额度是分开的。

### OpenCode Go

打开开关后，Tokenbit 用 OpenCode 保存的密钥查询它的[用量接口](https://opencode.ai/docs/console/go/)。Tokenbit 只保存密钥的摘要，不保存密钥。其他密钥放进 `TOKENBIT_GO_KEY`，或以 `TOKENBIT_GO_KEY_` 开头的变量。

OpenCode 公布了套餐的美元上限。登记你的套餐以后，Tokenbit 用这个上限，不再估算：

```sh
tokenbit plan set --subscription opencode-go --plan go
```

## 估值

估值是同样的 Token 按公开的 API 价格要花多少钱，不是账单。金额后面的加号表示有些请求用的模型没有已知价格。可以自己登记价格，单位是每百万 Token 的美元：

```sh
tokenbit price set --model MODEL --from 2026-12-01 --input 3 --output 15 --cache-read 0.3
```

一整份订阅值多少，由两次每周额度读数算出：两次之间的用量估值，除以这段时间用掉的额度比例。在其他电脑上的用量占额度，却不在本机的 Token 里，会让结果偏低。

账期默认是自然月，登记扣费日以后按扣费日算：

```sh
tokenbit billing set --subscription claude --day 12
tokenbit payment add --subscription claude --at 2026-12-01 --usd 200
```

## 速度

速度等于输出除以时间，输出含思考和工具调用，时间从第一个输出算到最后一个输出，不含之前的等待。所有工具用同一种算法，可以直接比较。各工具记录了哪些时间，见 [SOURCES.md](SOURCES.md#speed)。

## 多个账号

日志常常不写明请求由哪个账号付费。Tokenbit 不猜：不知道的部分留在总量里，并且标出来。你知道的可以登记。

1. `tokenbit discover` 列出发现的工具、目录、连接和账号。它不认识的目录用 `tokenbit profile add` 加进来。
2. `tokenbit binding set` 登记一条连接在一段时间里由谁付费，`--session` 只登记一个会话。
3. `tokenbit alias set` 给账号起名称。请不要用邮箱或密钥。

```sh
tokenbit binding set --client claude --connection anthropic --profile PROFILE \
  --account work --subscription claude --from 2026-12-01
tokenbit alias set --account ACCOUNT --name 工作
```

## 命令行

`tokenbit` 输出 JSON，读桌面应用上次保存的状态，从不联网。桌面应用先运行过一次才有结果。在 Mac 上，安装脚本把命令链接到 `~/.local/bin`，程序本身是 `Tokenbit.app/Contents/MacOS/Tokenbit`。在 Windows 上是应用目录里的 `tokenbit.com`。

| 命令 | 回答 |
|---|---|
| `windows` | 每份额度的最新读数、读数的时间和预测 |
| `usage` | 请求、Token 和估值，可按模型、项目、日期、会话等汇总 |
| `models` | 每个模型的花费、缓存命中和速度 |
| `economics` | 账期、订阅的价值、重置 |
| `report` | 一周和它的前一周 |
| `activity` | 会话，按最后一次活动排列 |
| `discover`、`status` | 发现了什么，哪些读不了 |
| `price`、`plan`、`billing`、`payment`、`reset`、`binding`、`alias`、`profile` | 你登记的内容，都可以列出、登记和撤销 |

- `tokenbit help` 解释每个字段，`tokenbit usage --help` 列出一条命令的参数。
- 日期是你所在时区的一天。含 `--from`，不含 `--until`。也可以写 `today` 和 `yesterday`。只有 `price` 的日期按 UTC。
- 列表最多 50 行，`omitted` 写出省略了几行，`--limit 0` 返回全部。合计总是覆盖全部。
- `null` 表示不知道，不表示零。
- 退出码 1 表示读不到索引，2 表示参数不对，130 表示被中断。

## 文件

| | Tokenbit 的目录 |
|---|---|
| macOS | `~/Library/Application Support/Tokenbit` |
| Windows | `%AppData%\Tokenbit` |

用 `TOKENBIT_DATA_DIR` 可以换一个目录。里面有索引和 `preferences.json`，后者保存你的设置和登记的内容。这个文件无效时 Tokenbit 停止读取，改好以后自动继续。

Tokenbit 在各工具的默认目录里找记录，也认 `CODEX_HOME`、`CLAUDE_CONFIG_DIR`、`XDG_DATA_HOME` 和 `XDG_CONFIG_HOME`。删掉的日志仍留在索引里，因为用量确实发生过。

## 卸载

退出 Tokenbit，删除应用、上面的目录和 `~/.local/bin/tokenbit`。在 Windows 上，先在系统设置的「已安装的应用」里卸载，再删除目录。
