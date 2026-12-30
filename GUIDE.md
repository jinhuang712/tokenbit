# Tokenbit guide

[中文](GUIDE_CN.md) · [Back to the README](README.md)

## The pages

| Page | What it answers |
|---|---|
| Overview | Usage and trends for your range, a year of activity, then each account’s current quotas |
| Models | Which models did the work, what they cost, how fast they write |
| Plan value | Value at API prices, share used, and any payments on record |
| Report | What changed between two weeks |
| Settings | Which plans are checked, which notices you get, and whether Tokenbit opens at login |

On Overview, click an account in the sidebar. Accounts such as ChatGPT 1 and ChatGPT 2 appear separately. Ask your agent to rename them. The main window shows one account at a time. Switching accounts keeps the dates you picked. A quota cycle follows the new account’s own reset schedule. Choose Overview to see all usage.

**Quota cycles.** Click a quota square in Overview to open that cycle. When you first open an account from the sidebar, Tokenbit prefers the current weekly cycle, then another active window with known bounds. Otherwise it shows the last seven days.

Last 7 days starts at local midnight six days ago. Current 7d starts when the weekly quota opened and runs to now. Use Quota cycles to pick a five-hour, weekly or monthly window. Previous opens the latest completed cycle on record. When the next cycle has yet to start, Quota cycles still lists the last observed one. The window sets the dates for all local usage by that account. Overlapping cycles count some of the same requests.

Open Models from a cycle to see usage and speed for the same account and time range. You can also open an account’s quota cycle from Plan value or Report. The date controls affect only the usage and models below them. For up to 31 days, hover over an hour or use the arrow keys to read its figures in that day’s row. Longer ranges show a trend chart. Where a request lacks an account, Tokenbit uses the creator and quota readings as clues. Unresolved requests stay in Overview, so individual accounts may add up to less.

**Choose a range.** Overview and Models share the dates you choose. Use the calendar to choose a common range, or click either end to edit it. Today counts from local midnight. The chart includes the preceding hours in a dimmer shade to show the last 24 hours. Current quotas, billing cycle estimates and the activity calendar keep their own dates. Plan value follows each plan’s billing cycle. Report compares calendar weeks starting on Monday.

**Explore a chart.** Click an hour or day with data in a usage or speed chart, or drag across several. Click an active day in the calendar to see that day. The back button beside the dates retraces your steps. Click a tool in the usage legend to see it alone, then click it again to restore the other tools. Right-click or press Space to pin a reading. Escape closes it. Tab into a chart, use the left and right arrows to move between readings and press Enter to open a range. In the activity calendar, left and right move by week and up and down move by day.

**Compare models.** Click a column heading in Models to sort, then click again to reverse the order. Click rows to pick any number of models: the chart keeps them in colour and turns the rest gray. Click a row again to let go of it, or choose Show all. With two picked, Compare these two puts their rows together with the differences. The chart groups some smaller models by colour. The table keeps their figures separate. When the speed chart shows only some models, the table heading tells you how many. Click a row that has no line to draw it as well.

Closing the window on a Mac leaves Tokenbit in the menu bar, where it keeps reading. Click a quota in the panel to find its account and window. Drag accounts to change their order or right-click the menu bar icon to quit. On Windows, Tokenbit exits when its window closes. There is no background service.

The window has no title bar: drag it by any free place at its top or in the sidebar. Where your system asks for less motion, the charts stand still.

## Quotas

On a new computer with no plans or usage, Overview lists supported tools and the state of their records. Use a tool and scan again. For a single eligible login, check the tool and account shown on Overview to allow automatic checks. Use Settings for multiple logins, keys or adapters.

Each square stands for 4% of the quota. Reset times use your local time zone. Amber means a quota has run out, or may run out before it resets. Hover over a quota or open a single plan to see the estimated gap before reset. Tokenbit uses the slower of two rates, one since the window opened and one over its most recent seventh. Notifications are on by default, once per window.

**Pace.** The white line marks how much of the window you would have used by now at an even pace. Amber blocks show usage beyond it. Tokenbit spreads what remains over the time until reset. The suggestion covers the next hour for a five-hour window and the next 24 hours for weekly and monthly windows. Each percentage is a share of that window’s full quota. Close to reset, you see the amount left until then. Keep windows separate. These suggestions do not change warnings.

A reading lasts 15 minutes. After that Tokenbit shows it as an old one, with its age, and does not guess that the quota came back. In the menu bar, a quota that has reset since its last reading shows a dash. When all windows on an account have reset, Overview shows one reset label and the age of the latest reading. Hover for the source and time of each reading.

Settings lists the plans that Tokenbit found on this computer, by their usage and quota readings of the last weeks. A plan that is missing appears once your agent records its billing day. A small blue mark at Settings means that there is a new plan whose check is off. It goes away once you have looked.

Each plan has a switch for automatic checks. Checks start off and go online only after you approve them. Tokenbit checks about every four minutes, or every minute when less than 10% is left or the reset is near. After an error it waits longer, up to 15 minutes. If a login expires, sign back in to the tool and choose Check again. Read the note before switching an account or key. Hover over Refresh to see when Tokenbit last read a quota. Settings shows the status of each plan.

### Codex

The logs of Codex hold quota readings, and Tokenbit uses these first. With the switch on, macOS also asks through the [app server](https://developers.openai.com/codex/app-server) of your Codex, with its login. Logins that only the system keychain holds do not work yet. After switching accounts, use Codex once with the new account. Check the account in Settings, then choose Approve account.

### Claude Code

Turn on Claude in Settings, and Tokenbit first reads any fresh local reading without going online:

- **Claude Code's built-in `/usage` cache** in `.claude.json`, updated whenever you open `/usage` in Claude Code.
- **[claude-super-statusline](https://github.com/jinhuang712/claude-super-statusline)** keeps live readings on your computer as you chat.
- **Your own [status line](https://code.claude.com/docs/en/statusline)** can pass on what it gets. Turn on Claude in Settings, then tell your agent: "Connect my status line to Tokenbit."

When no fresh local reading is available, macOS asks your local Claude Code CLI read-only inside a write sandbox (about every four minutes, with no prompts or token spend). The history of the Claude desktop app is read too, and merged by organization when available (it names no reset).

### Google AI Ultra

With the switch on, macOS runs [`agy usage --json`](https://antigravity.google/docs/cli/commands/usage/) with the login of the Antigravity CLI. Gemini and Claude/GPT have separate quotas there.

### OpenCode Go

With the switch on, Tokenbit asks the [usage interface](https://opencode.ai/docs/console/go/) of OpenCode with the key that OpenCode keeps. It stores a digest of the key, never the key. Further keys go into `TOKENBIT_GO_KEY`, or a name that starts with `TOKENBIT_GO_KEY_`.

OpenCode publishes the limits of the plan in dollars. Tell your agent which plan you have, and Tokenbit uses these limits instead of an estimate.

## Value

API value is what the same tokens would cost at public API prices. A plus sign means some requests are missing prices. Plan value shows payments on record separately. It compares the value used to what you paid when prices, account attribution and payment records are complete. Your agent can look up and record missing prices.

What a whole plan is worth comes from two readings of its weekly quota: the value of the tokens between them, divided by the share of the quota they used. Work on another computer uses the quota but is missing from the tokens, so it makes the estimate too low. When an account has used more than its estimate, the share reads >100% and the estimate has a plus sign.

A billing cycle is a calendar month until the day is on record. Tell your agent: "Claude is billed on the 12th, and I paid $200 on December 1."

## Speed

The speed is the output, with thinking and tool calls, divided by the time from the first output to the last. The wait before the first output does not count. All tools are measured the same way, so you can compare them. [SOURCES.md](SOURCES.md#speed) says which times each tool records.

## More than one account

The logs often do not say which account pays for a request. Tokenbit does not guess: what is unknown stays in the totals and is marked as such. Tell your agent what you know:

- who pays for a tool, and since when: "Since December 1, my work account pays for Claude Code."
- a name for an account: "Call that account Work." Do not use an email address or a key.
- a folder with logs that Tokenbit does not know: "Read the logs in this folder too."

## Your agent

Your agent uses the `tokenbit` command, which reads what the app saved last. It never goes online by itself, but your agent sends the answers to its model, as it does with everything it reads. The app has to run once before the first answer.

Say this to your agent once: "Read https://github.com/jinhuang712/tokenbit/blob/main/CLI.md, and use Tokenbit when I ask about my AI usage or quotas." That page tells it where the command is and how to use it.

## Files

| | Folder of Tokenbit |
|---|---|
| macOS | `~/Library/Application Support/Tokenbit` |
| Windows | `%AppData%\Tokenbit` |

`TOKENBIT_DATA_DIR` names another one. It holds the index and `preferences.json`, which has your settings and what you recorded. Tokenbit stops reading while that file is not valid, and goes on once you repair it.

Tokenbit looks for the tools in their usual folders and follows `CODEX_HOME`, `CLAUDE_CONFIG_DIR`, `XDG_DATA_HOME` and `XDG_CONFIG_HOME`. A log that you delete stays in the index: its usage was real.

## Remove it

Quit Tokenbit, then delete the app, the folder above and `~/.local/bin/tokenbit`. On Windows, use *Installed apps* in the settings of the system, then delete the folder.
