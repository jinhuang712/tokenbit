<div align="center">

<img src="assets/icon.png" alt="Tokenbit 的图标：九个方块，亮着几个" width="104">

# Tokenbit

**看清 AI 订阅还剩多少，用掉了多少。**

[![CI](https://github.com/jinhuang712/tokenbit/actions/workflows/ci.yml/badge.svg)](https://github.com/jinhuang712/tokenbit/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/jinhuang712/tokenbit?include_prereleases&label=release&color=56677f)](https://github.com/jinhuang712/tokenbit/releases)
[![Pure Go with MyGo](https://img.shields.io/badge/pure_Go-MyGo-56677f)](https://github.com/egoist/mygo)
[![License: MIT](https://img.shields.io/badge/license-MIT-56677f)](LICENSE)

[官网](https://project.huangjin.online/tokenbit/zh-CN/) · [使用指南](GUIDE_CN.md) · [更新日志](CHANGELOG.md) · [English](README.md)

<picture><source media="(prefers-reduced-motion: reduce)" srcset="docs/pictures/overview-zh.png"><img src="docs/pictures/tour-zh.gif" alt="依次走过窗口的每个页面：总览、模型分析、速度、周期账本、报告、配置和单份订阅" width="900"></picture>

</div>

Claude Code、Codex、Antigravity、Gemini CLI 和 OpenCode 都会在本机记下自己的用量。Tokenbit 读这些日志，放进一个窗口：额度还剩多少，用了多少 Token，按 API 价格值多少钱，每个模型输出有多快。它不改动这些工具，也不需要注册账号。你的 Agent 能读到同样的数字，所以也可以[直接问它](#直接问你的-agent)。

Tokenbit 用**纯 Go** 写成，界面用 [MyGo](https://github.com/egoist/mygo)。窗口由 MyGo 直接绘制，所以只有一个程序，不用 cgo，也没有内嵌浏览器。

## 能看到什么

| 页面 | 内容 |
|---|---|
| **总览** | 每份额度还剩多少，今天用了多少，近一年的活跃度 |
| **模型分析** | 每个模型逐日的 Token、估值、缓存命中和输出 |
| **速度** | 每个模型每秒输出多少 Token，按日志里的时间算 |
| **周期账本** | 一份订阅按 API 价格值多少，已经用掉多少 |
| **报告** | 这一周和前一周的同一段时间放在一起 |
| **单份订阅** | 它的额度、价值和模型放在一页 |

工作时窗口会自己更新：新的数字几秒内滚动到位，没变的保持不动。按目前的速度会在重置前用完的额度显示成琥珀色，也可以发通知。

在 Mac 上，点菜单栏图标就能看到同样的余量。

<div align="center">

<picture><source media="(prefers-reduced-motion: reduce)" srcset="docs/pictures/menu-bar-zh.png"><img src="docs/pictures/menu-bar-zh.gif" alt="菜单栏面板：每份额度的余量，以及今天的 Token 和估值" width="336"></picture>

</div>

图中是一位虚构开发者的示例数据。界面有英文和中文，跟随系统语言。

## 占用小，更新快

| | |
|---|---|
| 内存 | Mac 上关掉窗口后不到 100 MB，Windows 上开着窗口不到 200 MB |
| 处理器 | 各工具都空闲时，不到一个核心的 1% |
| Token 和价值 | 工具写下日志后几秒内更新 |
| 额度 | 打开查询后约每四分钟更新一次，剩余不到 10% 或快要重置时每分钟一次 |
| Claude 的额度 | Claude Code 报出后半分钟内更新，它只在你使用时才报 |

用虚构数据测得。第一次启动要读完全部日志，处理器会忙一阵，内存会多占一些，直到退出 Tokenbit。

## 安装

### macOS 13 或更新版本

从[最新版本](https://github.com/jinhuang712/tokenbit/releases/latest)下载磁盘映像，打开后把 Tokenbit 拖进「应用程序」。它经过 Apple 公证，和其他应用一样直接打开。

更新时先退出 Tokenbit，再用新的磁盘映像做一遍。

### Windows x64 试用版

从 [Releases](https://github.com/jinhuang712/tokenbit/releases) 下载安装程序。它没有签名，SmartScreen 可能会先询问，选「更多信息」，再选「仍要运行」。菜单栏图标、开机启动，以及 ChatGPT 和 Google AI Ultra 的额度查询只有 macOS 有。

## 读哪些记录

| 工具 | 用量 | 额度 |
|---|---|---|
| Codex | 会话日志 | 会话日志，或用 Codex 的登录查询（macOS） |
| Claude Code | 会话日志 | 状态栏的读数（[怎么接](GUIDE_CN.md#claude-code)） |
| Antigravity | 桌面应用和命令行的会话 | 用命令行的登录查询（macOS） |
| OpenCode | 它的数据库 | 用 OpenCode Go 的密钥查询 |
| Gemini CLI | 会话日志 | 无 |

Tokenbit 只知道这台电脑上发生的事。在其他电脑或网页里的用量会占额度，但不在 Token 和估值里。

## 什么会离开这台电脑

默认什么都不会。你在「配置」里打开某个订阅的额度查询以后，Tokenbit 运行时大约每四分钟用工具已有的登录问一次这家服务。Tokenbit 没有服务器，也不收集遥测。

提问和回答的内容不进它的索引。索引里只有数量、时间、模型名称和路径的摘要。

## 直接问你的 Agent

窗口和菜单栏给你看，`tokenbit` 命令给你的 Agent 用。Claude Code、Codex 或其他能运行命令的 Agent 都可以。第一次先告诉它：

> 读一下 https://github.com/jinhuang712/tokenbit/blob/main/CLI.md ，以后我问 AI 用量和额度就用 Tokenbit。

然后用你自己的话说：

| 你说 | Agent 做什么 |
|---|---|
| Claude 还剩多少？ | 查额度，看能不能撑到重置 |
| Opus 变慢了吗？ | 比较这周和上周 |
| Claude 每月 12 日扣费。 | 登记下来，窗口随之更新 |

窗口不改任何数字。你知道而日志里没有的事，都告诉 Agent。它的参考手册是 [CLI.md](CLI.md)（英文）。

## 自己构建

需要 Go 1.27.3 或更新版本。

```sh
make test       # 测试
make macos      # dist/darwin-universal/Tokenbit.app 和磁盘映像
make windows    # dist/windows-amd64/Tokenbit.exe，装了 NSIS 时还有安装程序
make sample     # 一个带示例日志的用户目录，不用自己的数据也能试
```

```
src/
├── pages/      画窗口和菜单栏面板
├── desktop/    运行它们，更新数字
├── cli/        回答你的 Agent
├── adapter/    读 Claude Code、Antigravity、Gemini CLI 和 OpenCode 的日志
├── codex/      读 Codex 的日志
├── quota/      查询额度
├── meter/      价格、订阅和预测
├── index/      保存计数，回答页面和命令
├── sample/     写示例日志
└── console/    Windows 终端里的 `tokenbit` 命令
```

[SOURCES.md](SOURCES.md) 写明各种日志的格式和数字的局限。项目计划在 `project.pmo` 里，用 [pmo](https://github.com/jinhuang712/pmo) 阅读。

## 许可

[MIT](LICENSE)。安装包里用到的作品和它们的许可见 [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES)。各工具的图标来自 [Lobe Icons](https://github.com/lobehub/lobe-icons)，归各自所有者。Tokenbit 与 OpenAI、Anthropic、Google 和 OpenCode 没有从属关系。
