# The `tokenbit` command

This page is for coding agents. People use the window and the menu bar, and ask you for the rest. Their guide is [GUIDE.md](GUIDE.md).

`tokenbit` answers in JSON, reads the last state that the app saved, and never goes online. The app has to run once before the first answer. Start with `tokenbit help`, which explains every field; `tokenbit usage --help` lists the flags of one command.

| Where it is | |
|---|---|
| macOS | `/Applications/Tokenbit.app/Contents/MacOS/Tokenbit` |
| macOS, once it is linked | `~/.local/bin/tokenbit` |
| Windows | `tokenbit.com`, in the folder of the app |

On a Mac, link it once, so that `tokenbit` is enough from then on:

```sh
mkdir -p ~/.local/bin
ln -sf /Applications/Tokenbit.app/Contents/MacOS/Tokenbit ~/.local/bin/tokenbit
```

When the owner asks you to install or update Tokenbit on a Mac, this script takes the newest release, checks it, puts the app into `/Applications` and links the command:

```sh
curl -fsSL https://raw.githubusercontent.com/jinhuang712/tokenbit/main/get.sh | bash
```

## Answer a question

| Command | Answer |
|---|---|
| `windows` | the latest reading of each quota, with its age and its forecast |
| `usage` | requests, tokens and value, by model, project, day, session and more |
| `models` | each model with its cost, cache hits and speed |
| `economics` | billing cycles, the worth of the plans, resets |
| `report` | a week beside the one before it |
| `activity` | sessions by their last sign of life |
| `discover`, `status` | what was found, and what could not be read |

```sh
tokenbit windows --subscription claude
tokenbit usage --group-by model --from 2026-12-01
```

- A date is a day of the time zone of the machine. `--from` is included and `--until` is not. `today` and `yesterday` work too. Only the dates of `price` are in UTC.
- Lists hold 50 rows. `omitted` counts the rest, and `--limit 0` returns all of them. The totals always cover everything.
- `null` means unknown, never zero.
- The exit code is 1 when the index cannot be read, 2 for a wrong argument, and 130 when stopped.

## Record what the owner tells you

Record only what the owner confirmed. `price`, `plan`, `billing`, `payment`, `reset`, `binding`, `alias` and `profile` can each list, set or add, and remove. The app picks the change up by itself.

```sh
# the day a plan is billed, and a payment
tokenbit billing set --subscription claude --day 12
tokenbit payment add --subscription claude --at 2026-12-01 --usd 200

# the plan of OpenCode Go, whose limits are published in dollars
tokenbit plan set --subscription opencode-go --plan go

# the price of a model, in dollars per million tokens
tokenbit price set --model MODEL --from 2026-12-01 --input 3 --output 15 --cache-read 0.3
```

### Who pays

1. `tokenbit discover` lists the subscriptions, tools, folders, connections and accounts that were found. To add a subscription that is not among them, record its billing day. Add a folder that it does not know with `tokenbit profile add`.
2. `tokenbit binding set` says who pays for a connection during some time. `--session` limits it to one session.
3. `tokenbit alias set` gives an account a name. Do not use an email address or a key.

```sh
tokenbit binding set --client claude --connection anthropic --profile PROFILE \
  --account work --subscription claude --from 2026-12-01
tokenbit alias set --account ACCOUNT --name Work
```

### The quota of Claude Code

Claude Code tells its quota only to its status line. Without [claude-super-statusline](https://github.com/jinhuang712/claude-super-statusline), let the status line of the owner send the JSON that it gets to this command as well. The owner turns on Claude in Settings first; `tokenbit discover` then gives both values under `quota_refresh`.

```sh
tokenbit claude-statusline --profile PROFILE --account ACCOUNT
```
