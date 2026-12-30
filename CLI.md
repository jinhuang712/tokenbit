# The `tokenbit` command

This page is for coding agents. People use the window and the menu bar, and ask you for the rest. Their guide is [GUIDE.md](GUIDE.md).

`tokenbit` answers in JSON, reads the last state that the app saved, and never goes online itself. The app has to run once before the first answer. Start with `tokenbit help`, which explains every field; `tokenbit usage --help` lists the flags of one command.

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
| `windows` | the latest reading of each quota, with its age and its forecast; what is no window of time, such as a balance, is under `observations` |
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

### Usage in a quota cycle

Find the account, pool and window length in `tokenbit windows`. Pass that row’s `quota_cycle_group` as `GROUP`. The group follows the window across resets.

```sh
tokenbit usage --quota-cycle GROUP --group-by model
tokenbit models --quota-cycle GROUP --previous
```

The current range starts at `quota_cycle.starts_at` and stops at query time. `quota_cycle.resets_at` is the full end. `--previous` uses the most recent completed cycle on record. Bounds include the start and exclude the end. A confirmed refill can shorten a cycle. Check `filter` for the actual query interval and `quota_cycle.has_previous` for available history.

The pool supplies the dates. Usage covers the selected account, including inferred attribution, just as on its desktop page. Do not sum overlapping windows. Omit `--subscription`, `--account`, `--include-inferred`, `--from` and `--until`. If no reliable cycle is available, the command exits 1 with `quota_cycle_unavailable`, `reason` and `has_previous`. A missing cycle tells you nothing about usage.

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
tokenbit binding set --client claude --connection default --profile PROFILE \
  --account work --subscription claude --from 2026-12-01
tokenbit alias set --account ACCOUNT --name Work
```

### The quota of Claude Code

Once Claude is switched on in Settings, Tokenbit first reads any fresh local reading — the `/usage` cache in `.claude.json`, readings saved by [claude-super-statusline](https://github.com/jinhuang712/claude-super-statusline), or a connected status line. When no fresh local reading is available on macOS, it asks the local `claude` CLI read-only through its SDK `get_usage` control protocol inside a write sandbox (about every four minutes, without sending prompts or touching local files). On systems without that sandbox or an older CLI, a custom status line can still pipe the JSON it receives to this command for live updates during active sessions (`tokenbit discover` gives both values under `quota_refresh`):

```sh
tokenbit claude-statusline --profile PROFILE --account ACCOUNT
```

## Teach Tokenbit another tool

Tokenbit reads a tool that it does not know through an adapter: a small program, in any language, that gets one JSON request on standard input and answers with one JSON object per line. The commands are the same on macOS and Windows.

| Command | What it does |
|---|---|
| `adapter init ID [--dir DIR]` | writes a starter in Go that can be built as it is; its README has the protocol |
| `adapter check DIR` | runs `discover`, `usage` and `quota.local` offline and says what breaks the protocol, without adding it |
| `adapter add DIR [--link]` | registers a copy, or with `--link` the folder itself if no other user can write to it, and runs nothing |
| `adapter enable ID`, `adapter disable ID` | lets the app scan and read with it, offline, or stops that and its online quota check |
| `adapter list`, `adapter doctor [ID]` | what is registered, and how it is doing |
| `adapter scan [--adapter ID]` | looks right now and has the app do the same |
| `adapter remove ID` | takes it off, also when its entry is damaged; its usage, names and bindings stay |

```sh
tokenbit adapter init mytool --dir ~/mytool-adapter
cd ~/mytool-adapter && go build -o bin/adapter .   # on Windows: bin/adapter.exe, and only an .exe runs
tokenbit adapter check .
tokenbit adapter add .
tokenbit adapter enable mytool
```

- An adapter is a program that somebody wrote. Add and enable one only when the owner asked for it, and show the owner `capabilities`, `read_scopes`, `env_allow` and `network` first.
- Tokenbit pins the bytes of the manifest and of the program. After any change it refuses to run them, with `digest_mismatch`, until they are added and enabled again. Each run starts a private copy of the program, whose bytes were checked as they were copied, so that nobody can swap it in between. Other files in the folder are not pinned, and do not lie beside that copy.
- Enabling an adapter never turns on an online quota check. Only the owner does that, with the switch of the subscription in Settings. No command can.
- `isolation` says what the system enforces:
  - macOS runs it in a sandbox. It cannot write files outside of its temporary folder, open another app, send Apple events, start a job of launchd or change preferences, and offline it has no network. Online it reaches hosts, but no Unix socket of another program, such as Docker.
  - On macOS and Linux the process group of a run ends with it. A child that starts a session of its own (`setsid`) leaves that group and can go on; on macOS it stays in the sandbox.
  - Windows ends every process of a run, whatever it does. It does not keep a run from writing files or going online.
- `network.hosts` and `read_scopes` are what the adapter declares, for the owner to judge. No system enforces them: once the owner allows an online quota check, that run can reach any host.
- Paths, sessions and accounts are kept as digests alone. A model, connection, provider or version that looks like a path is not kept either.
- What an adapter brings is named `ext.<adapter>.<name>`, and every other command takes these names: `tokenbit usage --client ext.mytool.app`.

### Quotas of an adapter

An adapter that finds a login offers its quota. There are two ways to read one:

| Capability | When it runs |
|---|---|
| `quota.local` | with every scan while the adapter is enabled, offline |
| `quota.active` | online, and only while the switch of its subscription is on: about every four minutes, every minute when little is left or a reset is near, and later after a failure |

`tokenbit discover` lists the offers under `quota_offers`:

```json
{"adapter": "mytool", "client": "ext.mytool.app", "subscription": "ext.mytool.plan", "profile": "…", "account": "…", "local_only": false, "enabled": false, "available": true}
```

- `enabled` says that the owner turned the check on, and `quota_refresh` then has its state. `local_only` says that nobody is asked online. When `available` is false, `blocked_reason` says why, such as `adapter_disabled` or `digest_mismatch`.
- The switch is for this adapter as it is. When the adapter is turned off, removed or changed, the check ends at once, and an answer that is still on its way is dropped. Enabling the adapter again does not bring the check back: the owner turns it on again. What was read before stays.
- The check is also for one login. When somebody else has signed in, it goes off as `account_changed`, and nobody is asked again until the owner turns it on, which drops the readings of the login before. A switch that was pressed for an adapter that has just been replaced turns nothing on, and says `adapter_replaced`.
- An adapter can also read a quota with the login of a tool that Tokenbit knows, such as another provider in OpenCode. That quota has a subscription and a switch of its own, and changes nothing about the tool.

`tokenbit windows` has the readings. Windows of time are under `windows`, like all others. The rest is under `observations`, which is there only when there is something to show, and takes the same filters:

| `kind` | Figures |
|---|---|
| `balance` | `currency`, `remaining_amount`, `total_amount` if known |
| `budget` | `currency`, `used_amount`, `limit_amount`, `used_percent`, `resets_at` if known |
| `inventory` | `available`, `reset_type`, `expiries` |

Each has `as_of` and `stale`, and when it is stale a `status` that says why. When a quota was read in more than one way, such as from files and online, the reading that still holds is shown, and else the latest. A `currency` can be a unit of the service, such as `CREDITS`, which is no money.

### Usage without a program that fetches it

A tool that can tell its usage itself needs no program that fetches it. Hand its lines over, as in the answer to `usage`, for an adapter that is enabled:

```sh
tokenbit ingest --adapter mytool < usage.ndjson
```

What is handed over adds to what came before, and the same lines again change nothing. While the owner has turned a client off, its lines are not taken; `adapter doctor` counts them as `dropped_events`.
