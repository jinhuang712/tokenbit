# Changelog

What changed in each release of Tokenbit. Before 1.0, anything may change between versions.

## 0.1.5 — 2026-12-26

### Changed

- **The Chinese interface is written anew.** Its texts followed the English sentence by sentence. They now read as Chinese, and use the same words as the README and the guide. The English texts and everything else stay as they were.

## 0.1.4 — 2026-12-25

### Changed

- **Tokenbit for Mac is notarized by Apple.** Download the disk image, drag Tokenbit into Applications and open it. It needs no command in the terminal any more.
- **Your agent has one page to read.** [CLI.md](CLI.md) now tells it where the command is and how to link it, so it also works after an installation by hand.
- **The settings say how often a quota is asked for**: about every four minutes, and every minute when little is left. The README tells what Tokenbit takes of your computer.

## 0.1.3 — 2026-12-24

### Changed

- **Tokenbit takes less memory**, about half as much once its window is closed. What the index no longer needs goes back to the system, and while no window is open Tokenbit keeps only a small part of the index at hand.

### Fixed

- **Tokenbit no longer stands still after an update that brings new prices.** Opening Settings at that time could stop every page for minutes. Now only the requests whose estimate changes are worked out again.
- **A tip stays open while new figures come in.** Before, it closed after a few seconds under a resting pointer, and came back only when you moved it.

## 0.1.2 — 2026-12-23

### Changed

- **The overview is one long page.** Daily usage and activity each have the whole width, and the page scrolls as one, while the time range and the sidebar stay in place.
- **Activity shows a year**, with a square for each day with use and a dot for each day without. Beside its title stand the days with use and those in a row. Point at a day to read its tokens and the tools that used them.
- **Activity moves.** The squares grow from the first day to today when the page opens, and a ring goes out from today when a refresh brings more.

### Fixed

- **A quota that has reset no longer shows its old percentage in the window.** It says that the window has reset until there is a new reading, as the menu bar panel does.

## 0.1.1 — 2026-12-23

### Changed

- **Tokenbit lists the plans that it finds**, no longer the same four on every computer. It goes by the usage and the quota readings that are already there. Finding a plan turns nothing on: each quota check stays off until you switch it on, and a small mark at Settings tells you once that there is a new plan. Your agent can add a plan that was not found.

### Fixed

- **The switches in Settings are easier to use.** They are larger, on and off look different at a glance, and the words beside a switch turn it on too.
- **A quota check says what to do when it fails**, such as "Login expired: open Codex once", instead of "The client reported an error".
- **Turning a check off and on asks again at once** after you signed in. Before, it could wait up to 15 minutes.
- **The times of two quotas no longer run into each other** in a small window. The words give way, and an hourglass now marks a quota that may run out, as in the menu bar.
- **The menu bar panel keeps the 5-hour quota after its reset.** It shows a dash until there is a new reading, and says why there is none yet.

## 0.1.0 — 2026-12-23

The first public release, for macOS 13 or later, with a preview for Windows x64.

### What is in it

- **Overview** with the tokens, the value at API prices, the cache hits and the output of any time you choose, and what is left of each quota.
- **Quotas** of ChatGPT, Claude, Google AI Ultra and OpenCode Go. A quota turns amber when your pace would empty it before its reset, and Tokenbit can notify you.
- **Models** with the usage, the cost and the speed of each one, in tokens per second.
- **Billing cycles** with what a plan would be worth at API prices, and how much of it you used.
- **Report** that puts a week beside the one before it.
- **Menu bar** item on macOS with all quotas in a small panel.
- **A command for your agent**, `tokenbit`, so that you can ask it about your usage and tell it what the logs do not say.
- English and Chinese, after the language of the system.

### Good to know

- The packages are not signed by Apple or Microsoft. The [README](README.md#install) says how to open them.
- On Windows there is no menu bar item, no opening at login, and no quota check for ChatGPT and Google AI Ultra.
- Claude Code tells its quota only to its status line. The [guide](GUIDE.md#claude-code) shows two ways to pass it on.
