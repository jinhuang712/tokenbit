# Tokenbit 使用指南

[English](GUIDE.md) · [返回 README](README_CN.md)

## 页面

| 页面 | 内容 |
|---|---|
| 总览 | 剩余额度，以及所选时间范围内的用量 |
| 模型分析 | 各模型的用量、费用和输出速度 |
| 周期账本 | 每个订阅按 API 价格折算的总价值，以及已使用的部分 |
| 报告 | 本周与上周同期的变化 |
| 配置 | 额度查询、通知和开机启动的开关 |

在侧栏中点击某个订阅，前四个页面将只显示该订阅的数据，再次点击则恢复显示全部订阅。顶部的时间栏用于选择时间范围：点击日历图标可以选择常用范围，点击起止日期可以分别调整。你也可以在图表中点击某一天，或拖动选择连续几天。

在 macOS 上关闭窗口后，Tokenbit 会留在菜单栏并继续读取数据。点击菜单栏图标可以打开面板，查看各项剩余额度；右键点击图标可以退出。在 Windows 上，关闭窗口即退出 Tokenbit。Tokenbit 不安装后台服务。

窗口没有标题栏，拖动窗口顶部或侧栏的空白处即可移动。如果系统开启了「减少动态效果」，图表将不显示动画。

## 额度

每个方格代表 4% 的额度，下方显示重置时间。琥珀色表示额度可能在重置前用完。Tokenbit 会计算两个消耗速度，并采用较慢的一个进行预测：当前额度窗口开始以来的平均速度，以及最近七分之一个窗口内的平均速度。相关通知默认开启，每个窗口最多提醒一次。

每次读取的额度在 15 分钟内有效。超过 15 分钟后，Tokenbit 会将其标记为旧数据并注明读取时间，不会自行推测额度是否已经恢复。如果某项额度在上次读取后已经重置，菜单栏面板会用横线代替数值。

「配置」页面会列出在本机发现的订阅，依据是最近几周的用量和额度记录。如果缺少某个订阅，可以让 Agent 登记它的扣费日，登记后就会显示。「配置」旁的蓝色标记表示发现了新的订阅，但尚未开启额度查询；打开页面后标记会消失。

每个订阅都有独立的额度查询开关，默认全部关闭。在你开启之前，Tokenbit 不会联网。开启后约每 4 分钟查询一次；剩余不足 10% 或临近重置时，每分钟查询一次。查询出错后，间隔会逐渐延长，最长为 15 分钟。如果是登录出错，请先在对应的工具中重新登录，再关闭并重新打开开关，Tokenbit 会立即重新查询。

### Codex

Codex 的日志中包含额度信息，Tokenbit 会优先使用。开启查询后，在 macOS 上还会通过 Codex 的 [app server](https://developers.openai.com/codex/app-server)，使用 Codex 的登录信息查询额度。暂不支持仅保存在系统钥匙串中的登录信息。切换 Codex 账号后，请关闭并重新打开开关。

### Claude Code

Claude Code 没有提供查询额度的命令，只会将额度发送给状态栏。你可以选择以下任意一种接入方式：

- **[claude-super-statusline](https://github.com/jinhuang712/claude-super-statusline)**：该插件会将额度保存在本地。在「配置」中开启 Claude 后，Tokenbit 会直接读取，不需要联网。
- **自定义[状态栏脚本](https://code.claude.com/docs/en/statusline)**：脚本可以将收到的数据转发给 Tokenbit。先在「配置」中开启 Claude，再告诉 Agent：“把我的状态栏接入 Tokenbit。”

Claude 的额度只在使用 Claude Code 期间更新。Tokenbit 也会读取 Claude 桌面应用的历史记录，但其中没有登录账号和重置时间，因此会单独显示。

### Google AI Ultra

开启查询后，Tokenbit 会在 macOS 上使用 Antigravity 命令行工具的登录信息，运行 [`agy usage --json`](https://antigravity.google/docs/cli/commands/usage/) 查询额度。Gemini 与 Claude/GPT 的额度分别计算。

### OpenCode Go

开启查询后，Tokenbit 会使用 OpenCode 保存的密钥访问其[用量接口](https://opencode.ai/docs/console/go/)。Tokenbit 只保存密钥的摘要，不保存密钥本身。如需添加其他密钥，请设置环境变量 `TOKENBIT_GO_KEY`，或名称以 `TOKENBIT_GO_KEY_` 开头的环境变量。

OpenCode 公布了各套餐以美元计算的用量上限。将你使用的套餐告诉 Agent 后，Tokenbit 会直接采用公布的上限，不再自行估算。

## 等价估值

等价估值是指同样的 Token 按公开的 API 价格折算的费用，并非实际账单。金额后的加号表示部分请求使用的模型没有价格信息。你可以让 Agent 查询价格并登记。

订阅的总价值根据两次每周额度读数推算：用两次读数之间的等价估值，除以这段时间内消耗的额度比例。在其他电脑上的使用会消耗额度，但不会计入本机的 Token 用量，因此推算结果可能偏低。

账期默认按自然月计算，登记扣费日后则按扣费日计算。你可以告诉 Agent：“Claude 每月 12 日扣费，12 月 1 日支付了 200 美元。”

## 速度

速度等于输出的 Token 数除以输出时长。输出包括思考和工具调用；时长从首个输出开始，到最后一个输出结束，不包括开始输出前的等待时间。所有工具采用相同的计算方法，因此可以直接比较。各工具记录的时间信息见 [SOURCES.md](SOURCES.md#speed)（英文）。

## 多个账号

日志中往往没有记录请求由哪个账号付费。对于无法确认的用量，Tokenbit 不会猜测，而是将其计入总量并注明。如果你了解实际情况，可以告诉 Agent：

- **付费账号**：“从 12 月 1 日起，Claude Code 由工作账号付费。”
- **账号名称**：“把这个账号命名为工作。”请勿使用邮箱或密钥作为名称。
- **其他日志目录**：“把这个目录中的日志也加入统计。”

## 使用 Agent 查询

Agent 通过 `tokenbit` 命令查询桌面应用最近一次保存的数据，因此需要先运行一次桌面应用。命令本身不会联网，但与 Agent 读取的其他内容一样，查询结果会发送给 Agent 所使用的模型。

首次使用时，将下面这句话发给 Agent：“请阅读 https://github.com/jinhuang712/tokenbit/blob/main/CLI.md ，以后我询问 AI 用量或额度时，使用 Tokenbit 查询。”该文档（英文）说明了命令的位置和用法。

## 数据目录

| 系统 | 目录 |
|---|---|
| macOS | `~/Library/Application Support/Tokenbit` |
| Windows | `%AppData%\Tokenbit` |

可以通过环境变量 `TOKENBIT_DATA_DIR` 指定其他目录。目录中包含索引和 `preferences.json`，后者保存你的设置和登记的信息。如果该文件格式有误，Tokenbit 会暂停读取，修正后自动恢复。

Tokenbit 会在各工具的默认目录中查找记录，也支持 `CODEX_HOME`、`CLAUDE_CONFIG_DIR`、`XDG_DATA_HOME` 和 `XDG_CONFIG_HOME`。删除日志不会影响已经统计的用量，相应记录仍保留在索引中。

## 卸载

在 macOS 上，退出 Tokenbit，然后删除应用、上述数据目录和 `~/.local/bin/tokenbit`。在 Windows 上，先在系统设置的「已安装的应用」中卸载 Tokenbit，再删除数据目录。
