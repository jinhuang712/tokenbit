<div align="center">

<img src="assets/icon.png" alt="Tokenbit's icon: nine squares, some lit" width="104">

# Tokenbit

**A light AI usage monitor, written in pure Go.**

[![CI](https://github.com/jinhuang712/tokenbit/actions/workflows/ci.yml/badge.svg)](https://github.com/jinhuang712/tokenbit/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/jinhuang712/tokenbit?include_prereleases&label=release&color=56677f)](https://github.com/jinhuang712/tokenbit/releases)
[![Pure Go with MyGo](https://img.shields.io/badge/pure_Go-MyGo-56677f)](https://github.com/egoist/mygo)
[![License: MIT](https://img.shields.io/badge/license-MIT-56677f)](LICENSE)

[Website](https://project.huangjin.online/tokenbit/) · [Guide](GUIDE.md) · [Changelog](CHANGELOG.md) · [中文](README_CN.md)

| Pure Go, with [MyGo](https://github.com/egoist/mygo) | Under 100 MB | Under 1% | 14 MB |
|:---:|:---:|:---:|:---:|
| no cgo, no browser inside | of memory in the menu bar | of one core while your tools rest | to download |

<picture><source media="(prefers-reduced-motion: reduce)" srcset="docs/pictures/overview-en.png"><img src="docs/pictures/tour-en.gif" alt="A tour of the window: the overview, the models, their speed, the plan value, the report, the settings and the page of one plan" width="900"></picture>

</div>

Claude Code, Codex, Antigravity, Gemini CLI and OpenCode already write down what they use on your computer. Tokenbit reads those logs and works out the rest: the quota that is left and when it runs out at your pace, the tokens, what they would cost at API prices, and how fast each model writes.

It is one small program with two sides: a window and a menu bar for you, and a command for [your coding agent](#ask-your-agent). It never writes to the tools, and it needs no account of its own.

## What it takes, measured

Tokenbit is written in **pure Go**, without cgo. [MyGo](https://github.com/egoist/mygo) draws the interface itself, so there is no browser inside.

| It takes | |
|---|---|
| Download | 14 MB for a Mac, 8 MB for Windows |
| Installed | 42 MB on a Mac, for Apple silicon and Intel in one app |
| Memory | less than 100 MB on a Mac once the window is closed, less than 200 MB on Windows with the window open |
| Processor | less than 1% of one core on a Mac while your tools rest |
| Processes | one; a quota check may start the command of its tool for a moment |
| Disk | about 3.3 MB for every 1,000 requests that it knows |

Memory and processor are measured again before every release, on a clean Mac and a clean Windows computer with the sample data. The first start reads all your logs: it keeps the processor busy for a while, and more of the memory until you quit Tokenbit.

**Under a heavy load** it stays small, too. On a Mac with 270,000 requests in the index and several agents at work, every sample with the window open stayed below 10% of one core and 200 MB of memory. While nothing of the window shows, Tokenbit refreshes itself less often.

| It is up to date | |
|---|---|
| Tokens and value | seconds after the tool writes its log |
| Quota | about every four minutes with its check on, and every minute when less than 10% is left or the reset is near |
| Quota of Claude | within half a minute after Claude Code tells it; on a Mac, Tokenbit asks Claude Code itself when no fresh reading is there |
| Answer to your agent | a quota in less than half a second while Tokenbit runs; it answers while the app is closed, too |

## What it shows

| Page | What it tells |
|---|---|
| **Overview** | usage and trends for the selected dates, a year of activity, and remaining quotas |
| **Models** | tokens, value, cache hits and output of each model, day by day, and how many tokens it writes per second |
| **Plan value** | what a plan would be worth at API prices, and how much of it you used |
| **Report** | this week beside the same part of the week before |
| **One plan** | remaining quota and pace by window, hourly usage and models for this or the previous quota cycle, and billing estimates |

The window keeps up while you work: new figures roll in within seconds, and what did not change stays still. A quota turns amber when your pace would empty it before it resets, and Tokenbit can send a notification.

On a Mac, the same quotas are one click away in the menu bar.

<div align="center">

<picture><source media="(prefers-reduced-motion: reduce)" srcset="docs/pictures/menu-bar-en.png"><img src="docs/pictures/menu-bar-en.gif" alt="The panel of the menu bar: what is left of each quota, and the tokens and the value of today" width="336"></picture>

</div>

The pictures show sample data of a developer who does not exist. The interface speaks English and Chinese, and follows the language of your system.

## Install

### macOS 13 or later

Download the disk image from the [latest release](https://github.com/jinhuang712/tokenbit/releases/latest), open it, and drag Tokenbit into Applications. Apple has notarized it, so it opens like any other app.

To update, quit Tokenbit and do the same with the new disk image.

### Windows x64, preview

Run the installer from the [releases](https://github.com/jinhuang712/tokenbit/releases). It is not signed, so SmartScreen may ask first: choose *More info*, then *Run anyway*. The menu bar item, opening at login and the quota checks for ChatGPT and Google AI Ultra are for macOS only.

## What it reads

| Tool | Usage | Quota |
|---|---|---|
| Codex | session logs | session logs, or a check with your Codex login (macOS) |
| Claude Code | session logs | what Claude Code saved or tells its status line, or a check with its own command (macOS) ([how](GUIDE.md#claude-code)) |
| Antigravity | conversations of the app and the CLI | a check with your CLI login (macOS) |
| OpenCode | its database | a check with your OpenCode Go key |
| Gemini CLI | session logs | none |

Tokenbit only knows what happened on this computer. Work on another machine or in a browser counts toward the quota, and is missing from the tokens and the value.

## What leaves your computer

Nothing, until you switch on a quota check in Settings. A check then asks the service of that plan, with the login that the tool already has, about every four minutes while Tokenbit runs. Tokenbit has no server and collects no telemetry.

Your prompts and the answers stay out of its index, which holds counts, times, model names and digests of the paths.

## Ask your agent

The window and the menu bar are for you. The `tokenbit` command is for your agent, be it Claude Code, Codex or another one that can run commands. Say this to it once:

> Read https://github.com/jinhuang712/tokenbit/blob/main/CLI.md, and use Tokenbit when I ask about my AI usage or quotas.

Then talk to it in your own words:

| You say | Your agent |
|---|---|
| How much of Claude is left? | reads the quota, and whether it lasts until the reset |
| Did Opus get slower? | compares this week with the last one |
| Claude is billed on the 12th. | records the day, and the window follows |

The window changes no figure. When you know something that the logs do not say, tell your agent. Its reference is [CLI.md](CLI.md).

## Build it

You need Go 1.27.3 or later.

```sh
make test       # the tests
make macos      # dist/darwin-universal/Tokenbit.app and a disk image
make windows    # dist/windows-amd64/Tokenbit.exe, and an installer with NSIS
make sample     # a home folder with sample logs, to try the app without yours
```

```
src/
├── pages/      draws the window and the panel of the menu bar
├── desktop/    runs them, and refreshes the figures
├── cli/        answers your agent
├── adapter/    reads the logs of Claude Code, Antigravity, Gemini CLI and OpenCode
├── codex/      reads the logs of Codex
├── quota/      asks for the quotas
├── meter/      the prices, the plans and the forecast
├── index/      keeps the counts, and answers the pages and the commands
├── sample/     writes the sample logs
└── console/    the `tokenbit` command in a Windows terminal
```

[SOURCES.md](SOURCES.md) describes the formats of the logs, and what the figures cannot tell. The plan of the project lives in `project.pmo`, in Chinese; read it with [pmo](https://github.com/jinhuang712/pmo).

## License

[MIT](LICENSE). The works inside the packages and their licences are in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES). The logos of the tools come from [Lobe Icons](https://github.com/lobehub/lobe-icons) and belong to their owners. Tokenbit is not affiliated with OpenAI, Anthropic, Google or OpenCode.
