# What Tokenbit reads, and what the figures cannot tell

Tokenbit counts what the tools wrote down on this computer. Usage of a website, a phone or another machine never shows up here. The formats below were checked on macOS against Codex 0.177 to 0.179, Claude Code 2.1.346 and 2.1.347, OpenCode 1.18 and 2.0, Antigravity 2.42 and its CLI 1.5. None of them is a public interface, so a new version of a tool may change them.

## Usage

| Tool | Where | What counts as one request |
|---|---|---|
| Codex | JSONL of the sessions, plain or packed with Zstandard | a response ID; in older logs, the difference of the running total, checked against the single report |
| Claude Code | JSONL under `projects` | the IDs of message and request; the parts of a streamed answer count once |
| OpenCode | `opencode.db`, old and new message tables | the message; an answer that OpenCode passed on from Claude Code counts once |
| Antigravity | the SQLite files under `conversations`, with their Protobuf records | a generation; retries are kept apart |
| Gemini CLI | JSON and JSONL under `tmp/*/chats` | the message ID, with later corrections |

- **Copies** A fork of a session repeats the requests of its parent. Tokenbit tells the inherited part from the new one by the IDs of the turns. While the parent is missing, it says so and does not guess from similar times or counts.
- **Routes** Claude Code notes in `api-request-route` how it reaches a model. Tokenbit keeps the login (`default`), a key of Anthropic (`anthropic-api`), a cloud (such as `amazon-bedrock`) and a custom endpoint (`custom-endpoint`) apart, and only the login points to the Claude subscription. A log that notes no route counts as the login. A subagent starts with the route of the session that started it. Where that session used several, or its log was never seen, the route is unknown. An unknown route points to no subscription, and neither does one on which copies of an answer disagree. Usage that an older version read from a log that is now deleted keeps the connection it had.
- **Tokens** The input contains what came from the cache and what was written to it. The output contains the reasoning that the tool reports.
- **Cache hits** The cache reads divided by the input of the same requests. Requests that do not report the cache are left out of both.
- **Value** The built-in prices are those of the standard service, as of the date in `price_basis`. Batch, priority and regional prices are not known. A model without a known price has no value, and the amount carries a plus sign.
- **Gaps** A line that cannot be read is a gap with a reason. A file that was deleted is none: what was read from it stays.

## Quota

| Tool | Source | Limits |
|---|---|---|
| Codex | `rate_limits` in the logs, or the app server | the account that created a session is not proof of who pays |
| Claude Code | `.claude.json` (`cachedUsageUtilization`), readings from claude-super-statusline, `rate_limits` from a status line, or on macOS the `claude` SDK `get_usage` control request | local readings within the last 15 minutes are used first; otherwise macOS asks `claude` read-only in a write sandbox (about every 4 minutes) |
| Claude desktop | `plan-usage-history.json` | names no reset, and an organization in place of a login |
| Antigravity | `agy usage --json` | the present login of the CLI; Gemini and Claude/GPT apart |
| OpenCode Go | the usage interface | one key that is switched on; more through the environment |

- When Claude Code refuses a request, its log says which window was full and when it resets. Tokenbit lists these refusals, and does not turn them into a reading.
- Readings of one source are never joined with those of another in a forecast.
- Two logs that contradict each other at the same moment give an unknown reading (`ambiguous_window`), not the better one.
- A quota that falls by up to 3 points and recovers within 10 minutes is taken as noise. Any other fall starts a new part, without a claim about why.

## Speed

The speed is the output divided by the time from the first output to the last. Tokenbit uses only times that a log records.

| Tool | Start | End | Left out |
|---|---|---|---|
| Claude Code | end of the first part, less its `thinkingDurationMs` or `toolInputStreamMs` | end of the last part | answers that begin with text |
| Codex | `started_at_ms` of the first reasoning or message | time of the last output | answers that begin with a tool call |
| Antigravity | the duration of the output in `gen_metadata`, a meaning inferred from the data | the same | retries |
| OpenCode | `firstToken` | `completed` | answers without a first token |

- Times below 50 ms are not used. An answer that is four times faster or slower than the median of its model counts as badly timed.
- The lowest, highest, median and latest speeds compare averages of single hours, each with at least 5 answers and 2,000 tokens. The average is all output over all time.
- `output_share` says how much of the output the speed covers.

## How it reads

- The databases of the tools are opened as plain files and copied to a private folder. SQLite opens the copy alone. The copy is deleted after the reading.
- A change in a folder only triggers a check. Recent files are looked at every 0.9 seconds and all files every 20, so a missed event costs little.
- The index holds counts, times, model names, connections and the place of the evidence. Sessions, accounts and paths become digests. Prompts, answers, keys and the addresses of endpoints are not stored.
- The checks that run a program of a tool (Codex, Antigravity CLI, Claude Code) do so in a sandbox of macOS, which stops it from writing outside its folder. Without the sandbox they do not run.

## Cost of running it

Measured on an Apple M5 Pro with 1,000 made-up Codex logs that hold 100,000 answers:

| | |
|---|---:|
| First reading of all logs | 7.6 s |
| A new line shows up, 95th percentile | 164 ms |
| `tokenbit usage` over seven days, 95th percentile | 160 ms |
| Processor while idle, of one core | 0.18% |

`go test ./src/index -run '^$' -bench '^BenchmarkEconomics$' -benchmem` repeats the measurement of the billing cycles.
