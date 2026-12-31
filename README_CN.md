<div align="center">

<img src="assets/icon.png" alt="Tokenbit 的图标：九个方格，其中几个亮起" width="104">

# Tokenbit

**纯 Go 编写的轻量 AI 用量监控工具**

[![CI](https://github.com/jinhuang712/tokenbit/actions/workflows/ci.yml/badge.svg)](https://github.com/jinhuang712/tokenbit/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/jinhuang712/tokenbit?include_prereleases&label=release&color=56677f)](https://github.com/jinhuang712/tokenbit/releases)
[![Pure Go with MyGo](https://img.shields.io/badge/pure_Go-MyGo-56677f)](https://github.com/egoist/mygo)
[![License: MIT](https://img.shields.io/badge/license-MIT-56677f)](LICENSE)

[官网](https://project.huangjin.online/tokenbit/zh-CN/) · [使用指南](GUIDE_CN.md) · [更新日志](CHANGELOG.md) · [English](README.md)

| 纯 Go + [MyGo](https://github.com/egoist/mygo) | 不到 100 MB | 不到 1% | 15 MB |
|:---:|:---:|:---:|:---:|
| 不依赖 cgo，不内嵌浏览器 | 常驻菜单栏时的内存 | 工具空闲时的 CPU | 安装包大小 |

<picture><source media="(prefers-reduced-motion: reduce)" srcset="docs/pictures/overview-zh.png"><img src="docs/pictures/tour-zh.gif" alt="界面演示：总览、模型分析、速度、订阅账本、报告、配置和单个订阅" width="900"></picture>

</div>

Tokenbit 是一款 AI 用量监控工具，支持 macOS 和 Windows。它读取 Claude Code、Codex、Antigravity、Gemini CLI 和 OpenCode 保存在本地的日志，汇总各订阅的剩余额度、Token 用量、等价估值，以及各模型的输出速度，并按当前用量预测额度何时用完。等价估值是指同样的 Token 按 API 价格折算的费用。

一个程序同时提供两种入口：窗口和菜单栏供你查看，命令行供 [Agent 查询](#让-agent-查询)，两边的数据相同。Tokenbit 以只读方式访问日志，不会修改工具的任何文件，也不需要注册账号。

## 实测占用

Tokenbit 完全使用 **Go** 编写，不依赖 cgo。界面由 [MyGo](https://github.com/egoist/mygo) 直接绘制，不内嵌浏览器。

| 占用 | 实测结果 |
|---|---|
| 安装包 | macOS 15 MB，Windows 8 MB |
| 安装后 | macOS 48 MB，同时支持 Apple 芯片和 Intel 芯片 |
| 内存 | macOS 关闭窗口后不到 100 MB，Windows 打开窗口时不到 200 MB |
| CPU | 在 macOS 上，各工具空闲时不到单个核心的 1% |
| 进程 | 1 个；查询额度时可能短暂启动对应工具的命令 |
| 磁盘 | 每 1,000 次请求约 2.1 MB |

内存和 CPU 在每个版本发布前都会重新实测，环境为全新的 macOS 和 Windows 系统，数据为示例日志。首次启动时需要读取全部历史日志，CPU 和内存占用会暂时升高，其中内存要到退出 Tokenbit 后才会完全释放。

**重度使用时**占用同样不高。在一台已有 27 万次请求记录、多个 Agent 同时运行的 Mac 上，打开窗口后的每次采样中，CPU 占用都不到单个核心的 10%，内存都不到 200 MB。窗口被完全遮挡时，后台刷新会自动放缓。

| 更新速度 | |
|---|---|
| Token 和估值 | 工具写入日志后，几秒内更新 |
| 额度 | 开启查询后约每 4 分钟更新一次；剩余不足 10% 或临近重置时，每分钟更新一次 |
| Claude 额度 | Claude Code 提供新数据后半分钟内更新；在 macOS 上，如果没有新读数，Tokenbit 会主动向 Claude Code 查询 |
| Agent 查询 | 应用运行时，0.5 秒内返回额度；应用未运行时也能查询 |

## 功能

| 页面 | 内容 |
|---|---|
| **总览** | 所选时段的用量与趋势、近一年的活跃度，以及当前剩余额度 |
| **模型分析** | 各模型每天的 Token 用量、等价估值、缓存命中和输出，以及每秒输出的 Token 数 |
| **订阅账本** | 每个订阅按 API 价格折算的总价值，以及本期已使用的部分 |
| **报告** | 本周与上周同期的对比 |
| **单个订阅** | 各窗口的剩余额度与建议用量、本轮和上一轮的逐小时用量、模型明细和账期估值 |

使用 AI 工具期间，窗口中的数据会自动更新。如果某项额度按当前速度会在重置前用完，它会显示为琥珀色，Tokenbit 也可以发送系统通知。

在 macOS 上，点击菜单栏图标即可查看各项剩余额度。

<div align="center">

<picture><source media="(prefers-reduced-motion: reduce)" srcset="docs/pictures/menu-bar-zh.png"><img src="docs/pictures/menu-bar-zh.gif" alt="菜单栏面板：各项剩余额度，以及今日的 Token 用量和估值" width="336"></picture>

</div>

图中均为虚构的示例数据。界面支持中文和英文，语言跟随系统设置。

## 安装

### macOS 13 及以上版本

从[最新版本](https://github.com/jinhuang712/tokenbit/releases/latest)页面下载磁盘映像，打开后将 Tokenbit 拖入「应用程序」文件夹。应用已通过 Apple 公证，可以直接打开。

更新时，先退出 Tokenbit，再用新版磁盘映像重复上述步骤。

### Windows x64 预览版

从 [Releases](https://github.com/jinhuang712/tokenbit/releases) 页面下载并运行安装程序。安装程序尚未签名，如果 SmartScreen 弹出提示，请依次选择「更多信息」和「仍要运行」。

菜单栏图标、开机启动，以及 ChatGPT 和 Google AI Ultra 的额度查询目前仅支持 macOS。

## 数据来源

| 工具 | 用量 | 额度 |
|---|---|---|
| Codex | 会话日志 | 会话日志，或使用 Codex 的登录信息查询（macOS） |
| Claude Code | 会话日志 | Claude Code 保存的读数或状态栏数据，或使用它的命令行查询（macOS）（[接入方法](GUIDE_CN.md#claude-code)） |
| Antigravity | 桌面应用和命令行工具的会话记录 | 使用命令行工具的登录信息查询（macOS） |
| OpenCode | 本地数据库 | 使用 OpenCode Go 的密钥查询 |
| Gemini CLI | 会话日志 | 暂不支持 |

Tokenbit 只统计本机的用量。在其他电脑或网页上使用 AI 会消耗额度，但不会计入 Token 用量和等价估值。

## 隐私

Tokenbit 默认不联网。只有在「配置」中开启某个订阅的额度查询后，它才会在运行期间使用工具已有的登录信息，约每 4 分钟向对应的服务商查询一次。Tokenbit 没有自建服务器，也不收集遥测数据。

本地索引只保存数量、时间、模型名称和路径摘要，不保存提问和回答的内容。

## 让 Agent 查询

窗口和菜单栏供你查看，`tokenbit` 命令供 Agent 调用。Claude Code、Codex 等能够执行命令的 Agent 都可以使用。首次使用时，将下面这句话发给 Agent：

> 请阅读 https://github.com/jinhuang712/tokenbit/blob/main/CLI.md ，以后我询问 AI 用量或额度时，使用 Tokenbit 查询。

之后直接提问即可：

| 你可以说 | Agent 会做什么 |
|---|---|
| Claude 还剩多少额度？ | 查询剩余额度，并判断能否用到重置 |
| Opus 变慢了吗？ | 对比本周与上周的输出速度 |
| Claude 每月 12 日扣费。 | 记录扣费日，窗口中的账期随之更新 |

窗口只用于查看，不能修改数据。对于日志中没有的信息，例如扣费日，可以告诉 Agent，由它登记。命令说明见 [CLI.md](CLI.md)（英文）。

## 从源码构建

需要 Go 1.27.3 或更高版本。

```sh
make test       # 运行测试
make macos      # 生成 dist/darwin-universal/Tokenbit.app 和磁盘映像
make windows    # 生成 dist/windows-amd64/Tokenbit.exe；如已安装 NSIS，同时生成安装程序
make sample     # 生成包含示例日志的用户目录，无需自己的数据即可试用
```

```
src/
├── pages/      绘制窗口和菜单栏面板
├── desktop/    运行窗口和面板，刷新数据
├── cli/        响应 Agent 的命令
├── adapter/    读取 Claude Code、Antigravity、Gemini CLI 和 OpenCode 的日志
├── codex/      读取 Codex 的日志
├── quota/      查询额度
├── meter/      价格、订阅和预测
├── index/      保存统计结果，供页面和命令查询
├── sample/     生成示例日志
└── console/    Windows 终端中的 `tokenbit` 命令
```

日志格式和数据的局限见 [SOURCES.md](SOURCES.md)（英文）。项目计划保存在 `project.pmo` 中，可以使用 [pmo](https://github.com/jinhuang712/pmo) 查看。

## 许可证

本项目基于 [MIT 许可证](LICENSE)开源。安装包中包含的第三方作品及其许可证见 [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES)。各工具的图标来自 [Lobe Icons](https://github.com/lobehub/lobe-icons)，版权归其所有者所有。Tokenbit 与 OpenAI、Anthropic、Google 和 OpenCode 均无关联。
