# Changelog

What changed in each release of Tokenbit. Before 1.0, anything may change between versions.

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
