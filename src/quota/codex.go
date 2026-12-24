package quota

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/version"
)

const (
	codexTimeout = 15 * time.Second
	codexMaxLine = 1 << 20
)

// Codex reads the ChatGPT quota associated with the selected Codex profile.
func Codex(ctx context.Context, s Source, home string) Result {
	// The app-server may follow the auth symlink for writes. Only launch where
	// command provides a write sandbox that protects the original auth file.
	if runtime.GOOS != "darwin" {
		return Result{Code: "unsupported_platform"}
	}
	if !filepath.IsAbs(home) || s.Account == "" || s.Profile == "" {
		return Result{Code: "identity_unavailable"}
	}
	auth := filepath.Join(home, "auth.json")
	credential, err := os.Lstat(auth)
	if err != nil || !credential.Mode().IsRegular() {
		return Result{Code: "auth_unavailable"}
	}
	ctx, cancel := context.WithTimeout(ctx, codexTimeout)
	defer cancel()
	cmd, cleanup, err := codexCommand(ctx)
	if err != nil {
		return Result{Code: startFailure(ctx, err)}
	}
	defer cleanup()
	if err := os.Symlink(auth, filepath.Join(cmd.Dir, "auth.json")); err != nil {
		return Result{Code: "auth_unavailable"}
	}
	result := runCodex(ctx, cmd, s)
	if result.Code == "" || result.Inventory != nil {
		current, err := os.Lstat(auth)
		if err != nil || !os.SameFile(credential, current) || credential.ModTime() != current.ModTime() || credential.Size() != current.Size() {
			return Result{Code: "account_changed"}
		}
	}
	return result
}

func codexCommand(ctx context.Context) (*exec.Cmd, func(), error) {
	cmd, cleanup, err := command(ctx, "codex", "app-server", "--listen", "stdio://",
		"-c", `cli_auth_credentials_store="file"`, "-c", "analytics.enabled=false",
		"-c", `otel.exporter="none"`, "-c", `otel.trace_exporter="none"`)
	if err != nil {
		return nil, nil, err
	}
	cmd.Args = append(cmd.Args, "--log-dir", cmd.Dir)
	cmd.Env = append(cmd.Env,
		"HOME="+cmd.Dir, "CODEX_HOME="+cmd.Dir, "CODEX_SQLITE_HOME="+cmd.Dir,
		// Managed auth can refresh automatically during quota reads. An invalid
		// endpoint prevents Codex from exchanging or rotating the refresh token.
		"CODEX_REFRESH_TOKEN_URL_OVERRIDE=disabled",
	)
	return cmd, cleanup, nil
}

func runCodex(ctx context.Context, cmd *exec.Cmd, s Source) Result {
	input, err := cmd.StdinPipe()
	if err != nil {
		return Result{Code: commandFailure(ctx, "provider_unavailable")}
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		return Result{Code: commandFailure(ctx, "provider_unavailable")}
	}
	defer output.Close()
	// Never surface app-server logs, which can contain user or backend data.
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return Result{Code: commandFailure(ctx, "provider_unavailable")}
	}
	defer func() {
		_ = killProcessGroup(cmd)
		_ = cmd.Wait()
	}()
	// Cancel pipe operations even if a subprocess inherited a pipe from Codex.
	stop := context.AfterFunc(ctx, func() {
		_ = input.Close()
		_ = output.Close()
	})
	defer stop()

	lines := bufio.NewScanner(output)
	lines.Buffer(make([]byte, 4096), codexMaxLine)
	rpc := codexRPC{input: json.NewEncoder(input), output: lines}
	result := rpc.readQuota(s, cmd.Dir)
	if ctx.Err() != nil {
		return Result{Code: commandFailure(ctx, "")}
	}
	return result
}

type codexRPC struct {
	input  *json.Encoder
	output *bufio.Scanner
	id     int
}

type codexRPCMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (rpc *codexRPC) call(method string, params map[string]any, result any) string {
	rpc.id++
	if err := rpc.input.Encode(map[string]any{"id": rpc.id, "method": method, "params": params}); err != nil {
		return "provider_unavailable"
	}
	for rpc.output.Scan() {
		var msg codexRPCMessage
		if err := json.Unmarshal(rpc.output.Bytes(), &msg); err != nil {
			return "invalid_response"
		}
		if msg.Method != "" {
			if code := handleCodexNotification(msg); code != "" {
				return code
			}
			continue
		}
		return decodeCodexResponse(msg, rpc.id, result)
	}
	if rpc.output.Err() != nil {
		return "invalid_response"
	}
	return "provider_unavailable"
}

func handleCodexNotification(msg codexRPCMessage) string {
	if msg.Method == "account/chatgptAuthTokens/refresh" {
		return "auth_unavailable"
	}
	if len(msg.ID) != 0 {
		return "unsupported_protocol"
	}
	if msg.Method == "account/updated" {
		var update struct {
			AuthMode string `json:"authMode"`
			Reason   string `json:"reason"`
		}
		// Routing discovery for the same authenticated owner is the only
		// account notification this connection can safely ignore.
		if json.Unmarshal(msg.Params, &update) != nil || update.Reason != "workspaceRoutingReady" || update.AuthMode != "chatgpt" {
			return "account_changed"
		}
	}
	return ""
}

func decodeCodexResponse(msg codexRPCMessage, wantID int, result any) string {
	var id int
	if err := json.Unmarshal(msg.ID, &id); err != nil || id != wantID {
		return "invalid_response"
	}
	if msg.Error != nil {
		return codexFailure(msg.Error.Code, msg.Error.Message)
	}
	if len(msg.Result) == 0 || msg.Result[0] != '{' || json.Unmarshal(msg.Result, result) != nil {
		return "invalid_response"
	}
	return ""
}

// Codex reports a refused request as "GET address failed: 401 Unauthorized; …".
var codexStatus = regexp.MustCompile(` failed: (\d{3})\b`)

// codexFailure names what went wrong. The message can hold data of the user,
// so nothing of it is passed on.
func codexFailure(code int, message string) string {
	const unknownMethod, invalidParams = -32601, -32602
	if code == unknownMethod || code == invalidParams {
		return "unsupported_protocol"
	}
	if strings.Contains(message, "authentication required") {
		return "auth_unavailable"
	}
	if strings.Contains(message, "error sending request") {
		return "network_error"
	}
	if status := codexStatus.FindStringSubmatch(message); status != nil {
		switch status[1] {
		case "401":
			return "unauthorized"
		case "403":
			return "not_entitled"
		case "429":
			return "rate_limited"
		}
	}
	return "provider_error"
}

type codexAccount struct {
	Account struct {
		Type string `json:"type"`
	} `json:"account"`
	Routing struct {
		ID string `json:"chatgptAccountId"`
	} `json:"workspaceRouting"`
	UserID string `json:"userId"`
}

type codexLimits struct {
	AccountID    string                 `json:"accountId"`
	Buckets      map[string]codexBucket `json:"rateLimitsByLimitId"`
	Fallback     codexBucket            `json:"rateLimits"`
	ResetCredits json.RawMessage        `json:"rateLimitResetCredits"`
}

type codexBucket struct {
	ID        string       `json:"limitId"`
	Primary   *codexWindow `json:"primary"`
	Secondary *codexWindow `json:"secondary"`
}

type codexWindow struct {
	Minutes int64    `json:"windowDurationMins"`
	Reset   int64    `json:"resetsAt"`
	Used    *float64 `json:"usedPercent"`
}

func (rpc *codexRPC) readQuota(s Source, home string) Result {
	var init struct {
		Home string `json:"codexHome"`
	}
	if code := rpc.call("initialize", map[string]any{
		"clientInfo":   map[string]string{"name": "tokenbit", "version": version.Number},
		"capabilities": map[string]bool{"experimentalApi": true},
	}, &init); code != "" {
		return Result{Code: code}
	}
	if !filepath.IsAbs(init.Home) || !sameCodexHome(init.Home, home) {
		return Result{Code: "profile_mismatch"}
	}
	if err := rpc.input.Encode(map[string]string{"method": "initialized"}); err != nil {
		return Result{Code: "provider_unavailable"}
	}
	accountParams := map[string]any{"refreshToken": false}
	var before codexAccount
	if code := rpc.call("account/read", accountParams, &before); code != "" {
		return Result{Code: code}
	}
	if before.Account.Type != "chatgpt" {
		return Result{Code: "auth_unavailable"}
	}
	if before.Routing.ID == "" {
		return Result{Code: "identity_unavailable"}
	}
	if meter.Hash(before.Routing.ID) != s.Account {
		return Result{Code: "account_mismatch"}
	}
	var limits codexLimits
	if code := rpc.call("account/rateLimits/read", map[string]any{"excludeResetCreditDetails": false}, &limits); code != "" {
		return Result{Code: code}
	}
	at := time.Now().UTC()
	if limits.AccountID != "" && meter.Hash(limits.AccountID) != s.Account {
		return Result{Code: "account_mismatch"}
	}
	var after codexAccount
	if code := rpc.call("account/read", accountParams, &after); code != "" {
		return Result{Code: code}
	}
	if after.Account.Type != before.Account.Type || after.UserID != before.UserID ||
		after.Routing.ID != before.Routing.ID {
		return Result{Code: "account_changed"}
	}
	result := Result{
		Subject:   s.Account,
		Samples:   limits.samples(s, at),
		Inventory: codexInventory(limits.ResetCredits, at),
	}
	if len(result.Samples) == 0 {
		result.Code = "no_windows"
		if result.Inventory == nil {
			result.Subject = ""
		}
	}
	return result
}

func sameCodexHome(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

func (l codexLimits) normalizedBuckets() map[string]codexBucket {
	if len(l.Buckets) > 0 {
		return l.Buckets
	}
	id := l.Fallback.ID
	if id == "" {
		id = "codex"
	}
	return map[string]codexBucket{id: l.Fallback}
}

type codexSampler struct {
	source Source
	at     time.Time
	seen   map[string]bool
}

func (l codexLimits) samples(s Source, at time.Time) []meter.Sample {
	buckets := l.normalizedBuckets()
	ids := make([]string, 0, len(buckets))
	for id := range buckets {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	sampler := codexSampler{source: s, at: at, seen: make(map[string]bool)}
	var samples []meter.Sample
	for _, id := range ids {
		pool := codexPoolLabel(id)
		if pool == "" {
			continue
		}
		samples = sampler.appendBucket(samples, pool, buckets[id])
	}
	return samples
}

func codexPoolLabel(id string) string {
	pool := meter.Label(id)
	if strings.EqualFold(pool, "codex") {
		return "codex"
	}
	return pool
}

func (cs *codexSampler) appendBucket(samples []meter.Sample, pool string, bucket codexBucket) []meter.Sample {
	for _, window := range [2]*codexWindow{bucket.Primary, bucket.Secondary} {
		sample, ok := codexWindowSample(cs.source, pool, cs.at, window)
		if !ok || cs.seen[sample.Key()] {
			continue
		}
		cs.seen[sample.Key()] = true
		samples = append(samples, sample)
	}
	return samples
}

func codexWindowSample(s Source, pool string, at time.Time, window *codexWindow) (meter.Sample, bool) {
	if window == nil || window.Used == nil {
		return meter.Sample{}, false
	}
	var reset time.Time
	if window.Reset != 0 {
		reset = time.Unix(window.Reset, 0)
	}
	sample := s.Sample(pool, at, reset, window.Minutes, *window.Used)
	sample.Fixed = !reset.IsZero()
	return sample, sample.Valid()
}
