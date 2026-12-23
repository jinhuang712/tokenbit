<div align="center">

<img src="assets/icon.png" alt="Tokenbit 的图标：九个方块，亮着几个" width="104">

# Tokenbit

**看清 AI 订阅还剩多少，用掉了多少。**

[![CI](https://github.com/jinhuang712/tokenbit/actions/workflows/ci.yml/badge.svg)](https://github.com/jinhuang712/tokenbit/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/jinhuang712/tokenbit?include_prereleases&label=release&color=56677f)](https://github.com/jinhuang712/tokenbit/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-56677f)](LICENSE)

[官网](https://project.huangjin.online/tokenbit/zh-CN/) · [使用指南](GUIDE_CN.md) · [更新日志](CHANGELOG.md) · [English](README.md)

<picture><source media="(prefers-reduced-motion: reduce)" srcset="docs/pictures/overview-zh.png"><img src="docs/pictures/overview-zh.gif" alt="总览：今天的 Token 和估值、近 30 天的每日用量，以及 ChatGPT、Claude、Google AI Ultra 和 OpenCode Go 的余量" width="900"></picture>

</div>

Claude Code、Codex、Antigravity、Gemini CLI 和 OpenCode 都会在本机记下自己的用量。Tokenbit 读这些日志，放进一个窗口：额度还剩多少，用了多少 Token，按 API 价格值多少钱，每个模型输出有多快。它不改动这些工具，也不需要注册账号。

## 能看到什么

<table>
<tr>
<td width="50%"><picture><source media="(prefers-reduced-motion: reduce)" srcset="docs/pictures/models-zh.png"><img src="docs/pictures/models-zh.gif" alt="模型分析"></picture><br><b>模型分析</b><br>每个模型逐日的 Token、估值、缓存命中和输出。</td>
<td width="50%"><img src="docs/pictures/speed-zh.png" alt="模型速度"><br><b>速度</b><br>每个模型每秒输出多少 Token，按日志里的时间算。</td>
</tr>
<tr>
<td><img src="docs/pictures/cycles-zh.png" alt="周期账本"><br><b>周期账本</b><br>一份订阅按 API 价格值多少，已经用掉多少。</td>
<td><img src="docs/pictures/report-zh.png" alt="报告"><br><b>报告</b><br>这一周和前一周的同一段时间放在一起。</td>
</tr>
</table>

工作时窗口会自己更新：新的数字几秒内滚动到位，没变的保持不动。按目前的速度会在重置前用完的额度显示成琥珀色，也可以发通知。

在 Mac 上，点菜单栏图标就能看到同样的余量。

<div align="center">

<picture><source media="(prefers-reduced-motion: reduce)" srcset="docs/pictures/menu-bar-zh.png"><img src="docs/pictures/menu-bar-zh.gif" alt="菜单栏面板：每份额度的余量，以及今天的 Token 和估值" width="336"></picture>

</div>

图中是一位虚构开发者的示例数据。界面有英文和中文，跟随系统语言。

## 安装

### macOS 13 或更新版本

```sh
curl -fsSL https://raw.githubusercontent.com/jinhuang712/tokenbit/main/get.sh | bash
```

它把 Tokenbit 放进 `/Applications`，把 `tokenbit` 命令放进 `~/.local/bin`。再运行一次就是更新。

也可以从 [Releases](https://github.com/jinhuang712/tokenbit/releases) 下载磁盘映像。Tokenbit 没有经过 Apple 公证，macOS 会拦下浏览器下载的版本。拖进 `/Applications` 以后运行一次：

```sh
xattr -dr com.apple.quarantine /Applications/Tokenbit.app
```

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

## 交给 Agent

窗口只用来看。其他事情都用 `tokenbit` 命令完成，它离线工作，输出 JSON，方便编程 Agent 使用：

```sh
tokenbit windows                                    # 每份额度还剩多少
tokenbit usage --group-by model --from 2026-12-01   # Token 和估值
tokenbit report                                     # 本周和上周
tokenbit help                                       # 全部命令和字段
```

告诉 Agent 某份订阅哪天扣费、某个登录由谁付费，它会用 `tokenbit billing` 或 `tokenbit binding` 登记。细节见[使用指南](GUIDE_CN.md)。

## 自己构建

需要 Go 1.27.3 或更新版本。Tokenbit 用 Go 和 [MyGo](https://github.com/egoist/mygo) 写成，用原生控件，不含网页视图。

```sh
make test       # 测试
make macos      # dist/darwin-universal/Tokenbit.app 和磁盘映像
make windows    # dist/windows-amd64/Tokenbit.exe，装了 NSIS 时还有安装程序
make sample     # 一个带示例日志的用户目录，不用自己的数据也能试
```

[SOURCES.md](SOURCES.md) 写明各种日志的格式和数字的局限。项目计划在 `project.pmo` 里，用 [pmo](https://github.com/jinhuang712/pmo) 阅读。

## 许可

[MIT](LICENSE)。安装包里用到的作品和它们的许可见 [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES)。各工具的图标来自 [Lobe Icons](https://github.com/lobehub/lobe-icons)，归各自所有者。Tokenbit 与 OpenAI、Anthropic、Google 和 OpenCode 没有从属关系。
