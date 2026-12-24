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

一次读数有效 15 分钟。过期以后 Tokenbit 把它显示成旧读数，写出多久以前读到，不会猜额度已经恢复。菜单栏里，上次读数之后已经重置的额度显示为一条横线。

「配置」列出在这台电脑上发现的订阅，依据是最近几周的用量和额度读数。没有列出的订阅，让 Agent 登记它的账单日后就会出现。「配置」旁边的蓝色小方点表示有新发现的订阅还没打开查询，看过以后就消失。

每份订阅有一个查询额度的开关，默认全部关闭。打开之前不联网。打开以后大约每四分钟查一次，剩余不到 10% 或快要重置时每分钟查一次。出错后逐渐延长间隔，最长 15 分钟。登录出错时，先重新登录，再把开关关掉打开，就会立即重查。

### Codex

Codex 的日志里有额度读数，Tokenbit 优先用它。打开开关后，macOS 还会通过 Codex 的 [app server](https://developers.openai.com/codex/app-server)，用它的登录查询。只存在系统钥匙串里的登录暂不支持。换登录以后，把开关关掉再打开。

### Claude Code

Claude Code 没有查询额度的命令，只把额度告诉状态栏。所以需要下面任意一种：

- **[claude-super-statusline](https://github.com/jinhuang712/claude-super-statusline)** 会把读数留在本机。在「配置」里打开 Claude，Tokenbit 就读这些读数，不联网。
- **你自己的[状态栏脚本](https://code.claude.com/docs/en/statusline)** 可以把收到的内容转给 Tokenbit。先在「配置」里打开 Claude，再告诉 Agent：“把我的状态栏接到 Tokenbit。”

只有在使用 Claude Code 的时候才有新读数。Claude 桌面应用的历史也会读取，单独列出，因为它没有写明登录和重置时间。

### Google AI Ultra

打开开关后，macOS 用 Antigravity 命令行的登录运行 [`agy usage --json`](https://antigravity.google/docs/cli/commands/usage/)。Gemini 和 Claude/GPT 的额度是分开的。

### OpenCode Go

打开开关后，Tokenbit 用 OpenCode 保存的密钥查询它的[用量接口](https://opencode.ai/docs/console/go/)。Tokenbit 只保存密钥的摘要，不保存密钥。其他密钥放进 `TOKENBIT_GO_KEY`，或以 `TOKENBIT_GO_KEY_` 开头的变量。

OpenCode 公布了套餐的美元上限。告诉 Agent 你用的是哪个套餐，Tokenbit 就用这个上限，不再估算。

## 估值

估值是同样的 Token 按公开的 API 价格要花多少钱，不是账单。金额后面的加号表示有些请求用的模型没有已知价格。可以让 Agent 查到价格，再登记进去。

一整份订阅值多少，由两次每周额度读数算出：两次之间的用量估值，除以这段时间用掉的额度比例。在其他电脑上的用量占额度，却不在本机的 Token 里，会让结果偏低。

账期默认是自然月，登记扣费日以后按扣费日算。告诉 Agent：“Claude 每月 12 日扣费，12 月 1 日付了 200 美元。”

## 速度

速度等于输出除以时间，输出含思考和工具调用，时间从第一个输出算到最后一个输出，不含之前的等待。所有工具用同一种算法，可以直接比较。各工具记录了哪些时间，见 [SOURCES.md](SOURCES.md#speed)。

## 多个账号

日志常常不写明请求由哪个账号付费。Tokenbit 不猜：不知道的部分留在总量里，并且标出来。你知道的可以告诉 Agent：

- 某个工具从什么时候起由谁付费：“从 12 月 1 日起，Claude Code 由工作账号付费。”
- 账号的名称：“把这个账号叫做工作。”请不要用邮箱或密钥。
- Tokenbit 不认识的日志目录：“这个目录里的日志也要读。”

## 你的 Agent

Agent 用 `tokenbit` 命令查询桌面应用上次保存的内容。命令本身从不联网，但 Agent 会把查到的结果发给它的模型，和它读到的其他内容一样。桌面应用先运行过一次才有结果。

第一次先告诉 Agent：“读一下 https://github.com/jinhuang712/tokenbit/blob/main/CLI.md ，以后我问 AI 用量和额度就用 Tokenbit。”那一页（英文）写着命令在哪里、怎样用。

## 文件

| | Tokenbit 的目录 |
|---|---|
| macOS | `~/Library/Application Support/Tokenbit` |
| Windows | `%AppData%\Tokenbit` |

用 `TOKENBIT_DATA_DIR` 可以换一个目录。里面有索引和 `preferences.json`，后者保存你的设置和登记的内容。这个文件无效时 Tokenbit 停止读取，改好以后自动继续。

Tokenbit 在各工具的默认目录里找记录，也认 `CODEX_HOME`、`CLAUDE_CONFIG_DIR`、`XDG_DATA_HOME` 和 `XDG_CONFIG_HOME`。删掉的日志仍留在索引里，因为用量确实发生过。

## 卸载

退出 Tokenbit，删除应用、上面的目录和 `~/.local/bin/tokenbit`。在 Windows 上，先在系统设置的「已安装的应用」里卸载，再删除目录。
