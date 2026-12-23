# Tokenbit guide

[中文](GUIDE_CN.md) · [Back to the README](README.md)

## The pages

| Page | What it answers |
|---|---|
| Overview | How much is left, and how much was used in the chosen time |
| Models | Which models did the work, what they cost, how fast they write |
| Billing cycles | What each plan would be worth at API prices, and how much of it is used |
| Report | What changed between two weeks |
| Settings | Which plans are checked, which notices you get, and whether Tokenbit opens at login |

A plan in the sidebar narrows the first four pages to that plan. Click it again to see all of them. The bar on top sets the time: the calendar opens the usual ranges, and each end opens a calendar of its own. You can also click a day of a chart, or drag over several.

Closing the window on a Mac leaves Tokenbit in the menu bar, where it keeps reading. The icon opens a small panel with every quota, and a right click offers to quit. On Windows, Tokenbit ends with its window. There is no background service.

The window has no title bar: drag it by any free place at its top or in the sidebar. Where your system asks for less motion, the charts stand still.

## Quotas

Each square stands for 4% of a quota. The time below it is the reset. An amber quota may run out before that, at the pace since the window started or that of the latest seventh of the window, whichever is slower. Notices about it are on by default, once for each window.

A reading lasts 15 minutes. After that Tokenbit shows it as an old one, with its age, and does not guess that the quota came back.

Settings has a switch for each plan. All of them are off at first, and nothing goes online until you turn one on. Tokenbit then asks about every four minutes, or every minute when less than 10% is left or the reset is near. After an error it waits longer, up to 15 minutes.

### Codex

The logs of Codex hold quota readings, and Tokenbit uses these first. With the switch on, macOS also asks through the [app server](https://developers.openai.com/codex/app-server) of your Codex, with its login. Logins that only the system keychain holds do not work yet. After you change the login, turn the switch off and on.

### Claude Code

Claude Code has no command that tells the quota. It tells its status line, so Tokenbit needs one of these:

- **[claude-super-statusline](https://github.com/jinhuang712/claude-code-super-statusline)** keeps the readings on your computer. Turn on Claude in Settings, and Tokenbit reads them. Nothing goes online.
- **Your own [status line](https://code.claude.com/docs/en/statusline)** can pass on what it gets. Turn on Claude in Settings, then send the same JSON to the command below. `tokenbit discover` gives both values under `quota_refresh`.

```sh
tokenbit claude-statusline --profile PROFILE --account ACCOUNT
```

Claude Code only tells the quota while you use it. The history of the Claude desktop app is read too, and shown apart, because it names neither the login nor the reset.

### Google AI Ultra

With the switch on, macOS runs [`agy usage --json`](https://antigravity.google/docs/cli/commands/usage/) with the login of the Antigravity CLI. Gemini and Claude/GPT have separate quotas there.

### OpenCode Go

With the switch on, Tokenbit asks the [usage interface](https://opencode.ai/docs/console/go/) of OpenCode with the key that OpenCode keeps. It stores a digest of the key, never the key. Further keys go into `TOKENBIT_GO_KEY`, or a name that starts with `TOKENBIT_GO_KEY_`.

OpenCode publishes the limits of the plan in dollars. Tell Tokenbit which plan you have, and it uses these limits instead of an estimate:

```sh
tokenbit plan set --subscription opencode-go --plan go
```

## Value

The value is what the same tokens would cost at the public API prices. It is no invoice. A plus sign after an amount means that some requests use a model without a known price. Set a price yourself, in dollars per million tokens:

```sh
tokenbit price set --model MODEL --from 2026-12-01 --input 3 --output 15 --cache-read 0.3
```

What a whole plan is worth comes from two readings of its weekly quota: the value of the tokens between them, divided by the share of the quota they used. Work on another computer uses the quota but is missing from the tokens, so it makes the estimate too low.

A billing cycle is a calendar month until you name the day:

```sh
tokenbit billing set --subscription claude --day 12
tokenbit payment add --subscription claude --at 2026-12-01 --usd 200
```

## Speed

The speed is the output, with thinking and tool calls, divided by the time from the first output to the last. The wait before the first output does not count. All tools are measured the same way, so you can compare them. [SOURCES.md](SOURCES.md#speed) says which times each tool records.

## More than one account

The logs often do not say which account pays for a request. Tokenbit does not guess: what is unknown stays in the totals and is marked as such. You can record what you know.

1. `tokenbit discover` lists the tools, folders, connections and accounts it found. Add a folder that it does not know with `tokenbit profile add`.
2. `tokenbit binding set` says who pays for a connection during some time. `--session` limits it to one session.
3. `tokenbit alias set` gives an account a name. Do not use an email address or a key.

```sh
tokenbit binding set --client claude --connection anthropic --profile PROFILE \
  --account work --subscription claude --from 2026-12-01
tokenbit alias set --account ACCOUNT --name Work
```

## The command

`tokenbit` answers in JSON, reads the last state that the app saved, and never goes online. The app has to run once before the first answer. On a Mac the install script links the command into `~/.local/bin`; the program itself is `Tokenbit.app/Contents/MacOS/Tokenbit`. On Windows it is `tokenbit.com`, in the folder of the app.

| Command | Answer |
|---|---|
| `windows` | the latest reading of each quota, with its age and its forecast |
| `usage` | requests, tokens and value, by model, project, day, session and more |
| `models` | each model with its cost, cache hits and speed |
| `economics` | billing cycles, the worth of the plans, resets |
| `report` | a week beside the one before it |
| `activity` | sessions by their last sign of life |
| `discover`, `status` | what was found, and what could not be read |
| `price`, `plan`, `billing`, `payment`, `reset`, `binding`, `alias`, `profile` | what you recorded; each can list, set or add, and remove |

- `tokenbit help` explains every field, and `tokenbit usage --help` the flags of a command.
- A date is a day of your time zone. `--from` is included and `--until` is not. `today` and `yesterday` work too. Only the dates of `price` are in UTC.
- Lists hold 50 rows. `omitted` counts the rest, and `--limit 0` returns all of them. The totals always cover everything.
- `null` means unknown, never zero.
- The exit code is 1 when the index cannot be read, 2 for a wrong argument, and 130 when stopped.

## Files

| | Folder of Tokenbit |
|---|---|
| macOS | `~/Library/Application Support/Tokenbit` |
| Windows | `%AppData%\Tokenbit` |

`TOKENBIT_DATA_DIR` names another one. It holds the index and `preferences.json`, which has your settings and what you recorded. Tokenbit stops reading while that file is not valid, and goes on once you repair it.

Tokenbit looks for the tools in their usual folders and follows `CODEX_HOME`, `CLAUDE_CONFIG_DIR`, `XDG_DATA_HOME` and `XDG_CONFIG_HOME`. A log that you delete stays in the index: its usage was real.

## Remove it

Quit Tokenbit, then delete the app, the folder above and `~/.local/bin/tokenbit`. On Windows, use *Installed apps* in the settings of the system, then delete the folder.
