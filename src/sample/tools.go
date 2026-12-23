package sample

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // the database of OpenCode

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// What the subscriptions would let through in a week, in dollars of the API.
const (
	claudeWeek = 190
	codexWeek  = 62
	googleWeek = 60
	goMonth    = 190
)

func (h *Home) claude() {
	use := habit{tool: "claude", busy: workdays(6.5), context: 150_000, models: []modelHabit{
		{name: "claude-opus-5-5", share: 5, speed: 118, from: steadyDay, until: 23, output: 900},
		{name: "claude-opus-5-6", share: 6, speed: 134, from: 22, output: 950},
		{name: "claude-sonnet-5-5", share: 2, speed: 164, from: steadyDay, until: 21, output: 700},
		{name: "claude-sonnet-5-6", share: 2, speed: 181, from: 20, output: 700},
		{name: "claude-haiku-5-5", share: 1, speed: 238, output: 420},
	}}
	sessions := h.sittings(use)
	h.claudeLogs(sessions)
	h.gauge(sessions, quota{"claude", "claude", "claude", []window{{fiveHours, claudeWeek / 7., 2*time.Hour + 20*minute}, {weekLength, claudeWeek, 41 * time.Hour}}})
}

// early is the time before the steady weeks, with one tool only. It comes
// last, so that the dice of the others fall as they would without it.
func (h *Home) early() {
	h.claudeLogs(h.between(habit{tool: "claude", busy: seldom, context: 90_000, models: []modelHabit{
		{name: "claude-opus-4-8", share: 3, speed: 74, until: 170, output: 700},
		{name: "claude-opus-5", share: 3, speed: 96, from: 169, output: 800},
		{name: "claude-sonnet-4-6", share: 1, speed: 88, output: 600},
	}}, firstDay, steadyDay+1))
}

func (h *Home) claudeLogs(sessions []session) {
	for _, one := range sessions {
		out := lines{home: h}
		for i, r := range one.replies {
			id := fmt.Sprintf("%s-%d", one.name, i)
			out.add(map[string]any{
				"type": "assistant", "uuid": id, "requestId": id, "sessionId": one.name, "version": "2.1.347",
				"cwd": "/sample/" + one.project, "timestamp": stamp(r.at), "thinkingDurationMs": r.took.Milliseconds(),
				"message": map[string]any{
					"id": id, "role": "assistant", "model": one.model, "content": []any{map[string]any{"type": "thinking"}},
					"usage": map[string]any{
						"input_tokens": r.fresh, "output_tokens": r.output,
						"cache_read_input_tokens": r.cached, "cache_creation_input_tokens": r.written,
					},
				},
			})
		}
		h.write(filepath.Join(".claude", "projects", one.project, one.name+".jsonl"), out.data)
	}
}

func (h *Home) codex() {
	use := habit{tool: "codex", busy: workdays(4), context: 180_000, models: []modelHabit{
		{name: "gpt-6.2-sol", share: 5, speed: 62, from: steadyDay, until: 34, output: 800},
		{name: "gpt-6.3-astra", share: 4, speed: 48, from: 33, output: 850},
		{name: "gpt-6.1-terra", share: 2, speed: 91, output: 500},
	}}
	sessions := h.sittings(use)
	spent := newMeter(sessions)
	short, long := window{fiveHours, codexWeek / 5., 3*time.Hour + 5*minute}, window{weekLength, codexWeek, 74 * time.Hour}
	for _, one := range sessions {
		out := lines{home: h}
		payload := func(at time.Time, kind string, body map[string]any) {
			out.add(map[string]any{"timestamp": stamp(at), "type": kind, "payload": body})
		}
		first := one.replies[0].at
		payload(first, "session_meta", map[string]any{"id": one.name, "cwd": "/sample/" + one.project, "cli_version": "0.179.0", "model_provider": "openai", "creator_account_id": account, "account_scoped": true})
		payload(first, "turn_context", map[string]any{"turn_id": one.name, "model": one.model})
		var total codex.Tokens
		for i, r := range one.replies {
			last := r.tokens()
			total = plus(total, last)
			payload(r.at, "event_msg", map[string]any{
				"type": "item_completed", "thread_id": one.name, "turn_id": one.name,
				"started_at_ms": r.at.Add(-r.took).UnixMilli(), "completed_at_ms": r.at.UnixMilli(), "content_token_count": r.output,
				"item": map[string]any{"type": "AgentMessage", "id": fmt.Sprintf("%s-%d", one.name, i), "phase": "final_answer"},
			})
			payload(r.at, "token_usage_record", map[string]any{
				"thread_id": one.name, "turn_id": one.name, "response_id": fmt.Sprintf("%s-%d", one.name, i), "model": one.model, "usage": last,
			})
			payload(r.at, "event_msg", map[string]any{
				"type": "token_count", "info": map[string]any{"total_token_usage": total, "last_token_usage": last},
				"rate_limits": map[string]any{"limit_id": "codex", "primary": h.limit(spent, short, r.at), "secondary": h.limit(spent, long, r.at)},
			})
		}
		h.write(filepath.Join(".codex", "sessions", first.Format("2006/01/02"), "rollout-"+one.name+".jsonl"), out.data)
	}
}

func plus(a, b codex.Tokens) codex.Tokens {
	return codex.Tokens{Input: a.Input + b.Input, Cached: a.Cached + b.Cached, Written: a.Written + b.Written, Output: a.Output + b.Output, Total: a.Total + b.Total}
}

func (h *Home) limit(spent spending, w window, at time.Time) map[string]any {
	start := w.start(h.Now, at)
	return map[string]any{
		"used_percent": spent.share(w, start, at), "window_minutes": int64(w.length / minute), "resets_at": start.Add(w.length).Unix(),
	}
}

func (h *Home) gemini() {
	use := habit{tool: "gemini", busy: workdays(2.6), context: 120_000, models: []modelHabit{
		{name: "gemini-4-hydrogen", share: 2, output: 700}, {name: "gemini-4-neon", share: 3, output: 800},
	}}
	sessions := withoutWrites(h.sittings(use))
	for _, one := range sessions {
		out := lines{home: h}
		folder := fmt.Sprintf("%x", sha256.Sum256([]byte("/sample/"+one.project)))
		out.add(map[string]any{"sessionId": one.name, "projectHash": folder, "lastUpdated": stamp(one.replies[len(one.replies)-1].at)})
		for i, r := range one.replies {
			t := r.tokens()
			out.add(map[string]any{
				"type": "gemini", "id": fmt.Sprintf("%s-%d", one.name, i), "timestamp": stamp(r.at), "model": one.model,
				"tokens": map[string]any{"input": t.Input, "cached": t.Cached, "output": t.Output, "thoughts": 0, "tool": 0, "total": t.Total},
			})
		}
		h.write(filepath.Join(".gemini", "tmp", folder, "chats", "session-"+one.name+".jsonl"), out.data)
	}
	// The quota comes from the login of the other tool, which is installed too.
	h.err = errors.Join(h.err, h.root.MkdirAll(filepath.Join(".gemini", "antigravity-cli", "conversations"), 0o700))
	h.gauge(sessions, quota{"google-ai-ultra", "antigravity-cli", "gemini", []window{{fiveHours, googleWeek / 5., 70 * minute}, {weekLength, googleWeek, 118 * time.Hour}}})
}

func (h *Home) openCode(ctx context.Context) {
	use := habit{tool: "opencode", busy: workdays(3.4), context: 90_000, models: []modelHabit{
		{name: "glm-5.3", share: 3, speed: 84, output: 700}, {name: "deepseek-v4.1-flash", share: 3, speed: 126, output: 650},
	}}
	sessions := withoutWrites(h.sittings(use))
	h.err = errors.Join(h.err, h.openCodeFile(ctx, sessions))
	h.gauge(sessions, quota{"opencode-go", "opencode", "go", []window{{fiveHours, goMonth / 5., 4 * time.Hour}, {weekLength, goMonth / 2., 26 * time.Hour}}})
}

func (h *Home) openCodeFile(ctx context.Context, sessions []session) (err error) {
	h.write(filepath.Join(".local", "share", "opencode", "opencode.db"), nil)
	if h.err != nil {
		return nil // reported already
	}
	db, err := sql.Open("sqlite", filepath.Join(h.Path, ".local", "share", "opencode", "opencode.db"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := insertSessions(ctx, tx, sessions); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

func insertSessions(ctx context.Context, tx *sql.Tx, sessions []session) error {
	if _, err := tx.ExecContext(ctx, `
		CREATE TABLE session_v2 (id TEXT PRIMARY KEY, directory TEXT, fork_session_id TEXT, fork_boundary TEXT);
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INT, time_created INT, time_updated INT, data TEXT)`); err != nil {
		return err
	}
	for _, one := range sessions {
		if _, err := tx.ExecContext(ctx, "INSERT INTO session_v2 VALUES (?,?,NULL,NULL)", one.name, "/sample/"+one.project); err != nil {
			return err
		}
		if err := insertReplies(ctx, tx, one); err != nil {
			return err
		}
	}
	return nil
}

func insertReplies(ctx context.Context, tx *sql.Tx, one session) error {
	for i, r := range one.replies {
		data, err := openCodeMessage(one.model, r)
		if err != nil {
			return err
		}
		at := r.at.UnixMilli()
		if _, err := tx.ExecContext(ctx, "INSERT INTO session_message VALUES (?,?,'assistant',?,?,?,?)", fmt.Sprintf("%s-%d", one.name, i), one.name, i, at, at, data); err != nil {
			return err
		}
	}
	return nil
}

func openCodeMessage(model string, r reply) (string, error) {
	from := r.at.Add(-r.took).UnixMilli()
	data, err := json.Marshal(map[string]any{
		"model": map[string]any{"providerID": "opencode-go", "id": model},
		"tokens": map[string]any{
			"input": r.fresh + r.written, "output": r.output, "reasoning": 0, "cache": map[string]any{"read": r.cached, "write": 0},
		},
		"time": map[string]any{"created": from - 900, "firstToken": from, "completed": r.at.UnixMilli()},
	})
	return string(data), err
}

// settings are what the developer told the app.
func (h *Home) settings() {
	prefs := meter.Preferences{
		Disabled: []string{}, Bindings: []meter.Binding{}, Payments: []meter.Payment{}, Prices: []meter.Price{}, Windows: h.windows,
		BillingDays: map[string]int{"claude": 3, "chatgpt": 9, "google-ai-ultra": 1, "opencode-go": 14},
		Plans:       map[string]string{"opencode-go": "go"}, Notifications: true,
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	h.err = errors.Join(h.err, err)
	h.write(filepath.Join("tokenbit", meter.PreferencesFile), bytes.TrimSpace(data))
}
