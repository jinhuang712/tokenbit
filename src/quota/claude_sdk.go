package quota

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	claudeSDKTimeout  = 15 * time.Second
	claudeSDKScanInit = 4 << 10
	claudeSDKMaxLine  = 2 << 20
	claudeSDKOrigin   = "claude_sdk"
)

type claudeReadTarget struct {
	dir, projects, pin string
	now                time.Time
}

// readClaudeWithSDK reads local Claude Code quota files first and falls back to
// Claude Code's read-only SDK control protocol inside a macOS write sandbox
// when no fresh local reading is available.
func readClaudeWithSDK(ctx context.Context, s Source, target claudeReadTarget) Result {
	home := filepath.Dir(target.projects)
	login := readClaudeLogin(home)
	local := login.quota(target.dir, s, target.projects, target.pin, target.now)
	local.Subject = login.organization()
	if len(local.Samples) > 0 || !isActiveClaudeHome(home) {
		return local
	}
	sdk := readClaudeSDK(ctx, s, home, login, target.now)
	if len(sdk.Samples) > 0 {
		return sdk
	}
	if claudeSDKUnavailable(sdk.Code) {
		return local
	}
	sdk.Subject = cmp.Or(sdk.Subject, local.Subject)
	return sdk
}

func claudeSDKUnavailable(code string) bool {
	return code == "unsupported_platform" || code == "client_missing" || code == "usage_unavailable"
}

// isActiveClaudeHome reports whether dir is the configuration folder of the
// live Claude Code CLI on this machine. Extra archive folders do not own the
// active CLI login.
func isActiveClaudeHome(dir string) bool {
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	userHome, err := os.UserHomeDir()
	if err != nil || userHome == "" {
		return false
	}
	active := filepath.Join(userHome, ".claude")
	if v := os.Getenv("CLAUDE_CONFIG_DIR"); v != "" && filepath.IsAbs(v) {
		active = filepath.Clean(v)
	}
	return sameCleanPath(dir, active)
}

func sameCleanPath(a, b string) bool {
	clean := func(p string) string {
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Clean(resolved)
		}
		return filepath.Clean(p)
	}
	return clean(a) == clean(b)
}

func readClaudeSDK(ctx context.Context, s Source, configDir string, login claudeLogin, now time.Time) Result {
	if runtime.GOOS != "darwin" {
		return Result{Code: "unsupported_platform"}
	}
	if configDir == "" || !filepath.IsAbs(configDir) {
		return Result{Code: "profile_inactive"}
	}
	ctx, cancel := context.WithTimeout(ctx, claudeSDKTimeout)
	defer cancel()
	cmd, cleanup, err := claudeSDKCommand(ctx, configDir)
	if err != nil {
		return Result{Code: startFailure(ctx, err)}
	}
	defer cleanup()
	return runClaudeSDK(ctx, cmd, s, login, now)
}

var claudeSDKProxyEnv = [...]string{
	"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
	"http_proxy", "https_proxy", "all_proxy", "no_proxy",
	"CLAUDE_CODE_PROXY_RESOLVES_HOSTS",
}

func claudeSDKCommand(ctx context.Context, configDir string) (*exec.Cmd, func(), error) {
	cmd, cleanup, err := command(ctx, "claude",
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--no-session-persistence",
		"--disable-slash-commands",
		"--strict-mcp-config",
		"--mcp-config", `{"mcpServers":{}}`,
		"--setting-sources", "",
		"--settings", `{"disableAllHooks":true}`,
	)
	if err != nil {
		return nil, nil, err
	}
	if name := currentUsername(); name != "" {
		cmd.Env = append(cmd.Env, "USER="+name, "LOGNAME="+name)
	}
	cmd.Env = append(cmd.Env, "DISABLE_AUTOUPDATER=1", "DISABLE_TELEMETRY=1")
	for _, key := range claudeSDKProxyEnv {
		if val := os.Getenv(key); val != "" {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	// Passing CLAUDE_CONFIG_DIR explicitly for the default ~/.claude folder makes
	// Claude Code look for ~/.claude/.claude.json instead of ~/.claude.json.
	if home, err := os.UserHomeDir(); err == nil && !sameCleanPath(configDir, filepath.Join(home, ".claude")) {
		cmd.Env = append(cmd.Env, "CLAUDE_CONFIG_DIR="+filepath.Clean(configDir))
	}
	return cmd, cleanup, nil
}

func currentUsername() string {
	if name := os.Getenv("USER"); name != "" {
		return name
	}
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}

func runClaudeSDK(ctx context.Context, cmd *exec.Cmd, s Source, login claudeLogin, now time.Time) Result {
	input, err := cmd.StdinPipe()
	if err != nil {
		return Result{Code: commandFailure(ctx, "provider_unavailable")}
	}
	defer func() { _ = input.Close() }()
	output, err := cmd.StdoutPipe()
	if err != nil {
		return Result{Code: commandFailure(ctx, "provider_unavailable")}
	}
	defer func() { _ = output.Close() }()
	// Never surface CLI stderr logs, which can contain user or backend details.
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return Result{Code: commandFailure(ctx, "provider_unavailable")}
	}
	defer func() {
		_ = killProcessGroup(cmd)
		_ = cmd.Wait()
	}()
	stop := context.AfterFunc(ctx, func() {
		_ = input.Close()
		_ = output.Close()
	})
	defer stop()

	lines := bufio.NewScanner(output)
	lines.Buffer(make([]byte, claudeSDKScanInit), claudeSDKMaxLine)
	rpc := claudeSDKClient{input: json.NewEncoder(input), output: lines}
	res := rpc.readQuota(s, login, now)
	_ = input.Close()
	if ctx.Err() != nil {
		return Result{Subject: res.Subject, Code: commandFailure(ctx, "")}
	}
	return res
}

type claudeSDKClient struct {
	input  *json.Encoder
	output *bufio.Scanner
}

type claudeSDKControlResponse struct {
	Subtype   string          `json:"subtype"`
	RequestID string          `json:"request_id"`
	Response  json.RawMessage `json:"response"`
	Error     string          `json:"error"`
}

func (c *claudeSDKClient) call(id string, req map[string]any) (claudeSDKControlResponse, string) {
	envelope := map[string]any{
		"type":       "control_request",
		"request_id": id,
		"request":    req,
	}
	if err := c.input.Encode(envelope); err != nil {
		return claudeSDKControlResponse{}, "provider_unavailable"
	}
	for c.output.Scan() {
		var msg struct {
			Type     string          `json:"type"`
			Response json.RawMessage `json:"response"`
		}
		if err := json.Unmarshal(c.output.Bytes(), &msg); err != nil {
			return claudeSDKControlResponse{}, "invalid_response"
		}
		if msg.Type != "control_response" {
			continue
		}
		var resp claudeSDKControlResponse
		if err := json.Unmarshal(msg.Response, &resp); err != nil {
			return claudeSDKControlResponse{}, "invalid_response"
		}
		if resp.RequestID != id {
			continue
		}
		return resp, ""
	}
	if c.output.Err() != nil {
		return claudeSDKControlResponse{}, "invalid_response"
	}
	return claudeSDKControlResponse{}, "provider_unavailable"
}

func (c *claudeSDKClient) readQuota(s Source, login claudeLogin, now time.Time) Result {
	initResp, code := c.call("1", map[string]any{"subtype": "initialize"})
	if code != "" {
		return Result{Code: code}
	}
	if initResp.Subtype != "success" {
		return Result{Code: mapClaudeSDKError(initResp.Error)}
	}
	var initBody struct {
		OrgUUID string `json:"stored_login_organization_uuid"`
	}
	if len(initResp.Response) > 0 && json.Unmarshal(initResp.Response, &initBody) != nil {
		return Result{Code: "invalid_response"}
	}
	org := cmp.Or(hashClaudeOrg(initBody.OrgUUID), login.organization())

	usageResp, code := c.call("2", map[string]any{"subtype": "get_usage", "skip_behaviors": true})
	if code != "" {
		return Result{Subject: org, Code: code}
	}
	if usageResp.Subtype != "success" {
		return Result{Subject: org, Code: mapClaudeSDKError(usageResp.Error)}
	}
	return parseClaudeSDKUsage(s, org, usageResp.Response, now)
}

func parseClaudeSDKUsage(s Source, org string, raw json.RawMessage, now time.Time) Result {
	var body struct {
		Available bool `json:"rate_limits_available"`
		Limits    *struct {
			FiveHour json.RawMessage `json:"five_hour"`
			SevenDay json.RawMessage `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return Result{Subject: org, Code: "invalid_response"}
	}
	if !body.Available || body.Limits == nil {
		if org == "" {
			return Result{Code: "auth_unavailable"}
		}
		return Result{Subject: org, Code: "no_windows"}
	}
	if org != "" {
		s.Account = s.claudeAccount(org)
	}
	at := now.UTC()
	var samples []meter.Sample
	for _, window := range [...]struct {
		data    json.RawMessage
		period  string
		minutes int64
	}{
		{body.Limits.FiveHour, "5h", 300},
		{body.Limits.SevenDay, "weekly", 10080},
	} {
		used, reset, ok := parseClaudeCacheWindow(window.data)
		if !ok {
			continue
		}
		sample := s.Sample("claude", at, reset, window.minutes, used)
		sample.Period = window.period
		sample.Origin = claudeSDKOrigin
		sample.Fixed = false
		samples = append(samples, sample)
	}
	samples = freshClaude(samples, at)
	if len(samples) == 0 {
		return Result{Subject: org, Code: "no_windows"}
	}
	return Result{Subject: org, Samples: samples}
}

var claudeSDKErrorRules = []struct {
	code  string
	words []string
}{
	{"usage_unavailable", []string{"not supported", "unsupported", "unknown"}},
	{"rate_limited", []string{"429", "rate limit", "rate_limit", "too many"}},
	{"auth_unavailable", []string{"401", "403", "unauthorized", "logged out", "not logged in", "auth", "credential", "token"}},
	{"timeout", []string{"timeout", "timed out"}},
	{"network_error", []string{"network", "fetch failed", "econn", "enotfound"}},
}

func mapClaudeSDKError(message string) string {
	lower := strings.ToLower(message)
	for _, rule := range claudeSDKErrorRules {
		for _, word := range rule.words {
			if strings.Contains(lower, word) {
				return rule.code
			}
		}
	}
	return "provider_error"
}
