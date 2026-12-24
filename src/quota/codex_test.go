package quota

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/version"
)

func TestCodexQuotaProtocol(t *testing.T) {
	for _, tc := range []struct {
		scenario string
		code     string
		pools    string
	}{
		{scenario: "multiple", pools: "codex,codex,codex-other"},
		{scenario: "fallback", pools: "codex"},
		{scenario: "missing-reset", pools: "codex"},

		{scenario: "missing-identity", code: "identity_unavailable"},
		{scenario: "mismatch-before", code: "account_mismatch"},
		{scenario: "mismatch-backend", code: "account_mismatch"},
		{scenario: "changed-after", code: "account_changed"},
		{scenario: "account-event", code: "account_changed"},
		{scenario: "non-chatgpt", code: "auth_unavailable"},
		{scenario: "refresh-request", code: "auth_unavailable"},
		{scenario: "wrong-profile", code: "profile_mismatch"},
		{scenario: "unsupported", code: "unsupported_protocol"},
		{scenario: "provider-error", code: "provider_error"},
		{scenario: "login-expired", code: "unauthorized"},
		{scenario: "malformed", code: "invalid_response"},
		{scenario: "oversize", code: "invalid_response"},
		{scenario: "bad-windows", code: "no_windows"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			s := Source{Client: "codex", Profile: "profile", Account: meter.Hash("fixture-account"), Subscription: "chatgpt"}
			result := runCodex(ctx, codexFixture(t, ctx, tc.scenario), s)
			if result.Code != tc.code {
				t.Fatalf("got code %q, want %q", result.Code, tc.code)
			}
			if result.Code != "" {
				if len(result.Samples) > 0 || result.Subject != "" || result.Inventory != nil {
					t.Fatal("unsuccessful result has attribution")
				}
				return
			}
			if result.Subject != s.Account {
				t.Fatal("subject differs from requested account")
			}
			var pools []string
			for _, sample := range result.Samples {
				pools = append(pools, sample.Pool)
				wantFixed := tc.scenario != "missing-reset"
				if !sample.Valid() || sample.Profile != s.Profile || sample.Account != s.Account || sample.Subscription != s.Subscription || sample.Fixed != wantFixed || sample.Reset.IsZero() == wantFixed {
					t.Fatalf("unexpected sample %+v", sample)
				}
			}
			if strings.Join(pools, ",") != tc.pools {
				t.Fatalf("got pools %v, want %s", pools, tc.pools)
			}
			if tc.scenario == "multiple" && (result.Samples[0].Minutes != 300 || result.Samples[1].Minutes != 10080 || *result.Samples[0].Used != 0) {
				t.Fatal("window durations or zero usage were lost")
			}
		})
	}
}

func TestCodexFailureNamesTheReason(t *testing.T) {
	const refused = "failed to fetch codex rate limits: GET https://fixture.invalid/usage failed: "
	for _, tc := range []struct {
		code          int
		message, want string
	}{
		{-32601, "", "unsupported_protocol"},
		{-32600, "codex account authentication required to read rate limits", "auth_unavailable"},
		{-32603, "failed to fetch codex rate limits: error sending request for url", "network_error"},
		{-32603, refused + "401 Unauthorized; body=429", "unauthorized"},
		{-32603, refused + "403 Forbidden", "not_entitled"},
		{-32603, refused + "429 Too Many Requests", "rate_limited"},
		{-32603, refused + "500 Internal Server Error", "provider_error"},
		{-32603, "", "provider_error"},
	} {
		if got := codexFailure(tc.code, tc.message); got != tc.want {
			t.Errorf("%d %q is %q, want %q", tc.code, tc.message, got, tc.want)
		}
	}
}

func TestCodexQuotaDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if result := runCodex(ctx, codexFixture(t, ctx, "hang"), Source{}); result.Code != "timeout" {
		t.Fatalf("got %q, want timeout", result.Code)
	}
	ctx, cancel = context.WithCancel(context.Background())
	cmd := codexFixture(t, ctx, "hang")
	cancel()
	if result := runCodex(ctx, cmd, Source{}); result.Code != "canceled" {
		t.Fatalf("got %q, want canceled", result.Code)
	}
}

func codexFixture(t *testing.T, ctx context.Context, scenario string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestCodexFixtureProcess$")
	cmd.Dir = t.TempDir()
	cmd.Env = append(cmd.Environ(), "TOKENBIT_TEST_CODEX_FIXTURE="+scenario)
	return cmd
}

var codexRefusals = map[string]string{
	"login-expired":  "failed to fetch codex rate limits: GET https://fixture.invalid/usage failed: 401 Unauthorized; body=fictional sensitive response",
	"provider-error": "fictional sensitive response",
}

func TestCodexFixtureProcess(t *testing.T) {
	scenario := os.Getenv("TOKENBIT_TEST_CODEX_FIXTURE")
	if scenario == "" {
		return
	}
	input := bufio.NewScanner(os.Stdin)
	output := json.NewEncoder(os.Stdout)
	read := func(method string, id int, check func(map[string]any) bool) {
		t.Helper()
		if !input.Scan() {
			t.Fatal("client ended before " + method)
		}
		var request struct {
			ID     int            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if json.Unmarshal(input.Bytes(), &request) != nil || request.ID != id || request.Method != method || (check != nil && !check(request.Params)) {
			t.Fatalf("unexpected %s request: %s", method, input.Bytes())
		}
	}
	reply := func(id int, result any) {
		t.Helper()
		if err := output.Encode(map[string]any{"id": id, "result": result}); err != nil {
			t.Fatal(err)
		}
	}
	// Failure responses contain data that must never be returned to callers.
	fmt.Fprintln(os.Stderr, "fictional sensitive stderr")
	read("initialize", 1, func(p map[string]any) bool {
		capabilities, _ := p["capabilities"].(map[string]any)
		client, _ := p["clientInfo"].(map[string]any)
		return capabilities["experimentalApi"] == true && client["version"] == version.Number
	})
	switch scenario {
	case "hang":
		input.Scan()
		return
	case "oversize":
		fmt.Fprintln(os.Stdout, strings.Repeat("a", codexMaxLine+1))
		return
	case "malformed":
		fmt.Fprintln(os.Stdout, "{fictional diagnostic")
		return
	case "unsupported":
		fmt.Fprintln(os.Stdout, `{"id":1,"error":{"code":-32601,"message":"fictional sensitive response"}}`)
		return
	}
	home, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if scenario == "wrong-profile" {
		home = "another-profile"
	}
	reply(1, map[string]any{"codexHome": home})
	if scenario == "wrong-profile" {
		return
	}
	read("initialized", 0, nil)
	checkNoRefresh := func(p map[string]any) bool { return p["refreshToken"] == false }
	read("account/read", 2, checkNoRefresh)
	account := map[string]any{
		"account":          map[string]any{"type": "chatgpt", "email": "fixture-account"},
		"workspaceRouting": map[string]any{"chatgptAccountId": "fixture-account"},
		"userId":           "fixture-user",
	}
	switch scenario {
	case "missing-identity":
		delete(account, "workspaceRouting")
	case "mismatch-before":
		account["workspaceRouting"] = map[string]any{"chatgptAccountId": "another-account"}
	case "non-chatgpt":
		account["account"] = map[string]any{"type": "apiKey"}
	}
	reply(2, account)
	if scenario == "missing-identity" || scenario == "mismatch-before" || scenario == "non-chatgpt" {
		return
	}
	read("account/rateLimits/read", 3, func(p map[string]any) bool { return p["excludeResetCreditDetails"] == false })
	switch scenario {
	case "account-event":
		fmt.Fprintln(os.Stdout, `{"method":"account/updated","params":{"authMode":null}}`)
		return
	case "refresh-request":
		fmt.Fprintln(os.Stdout, `{"id":"refresh","method":"account/chatgptAuthTokens/refresh"}`)
		return
	}
	if message := codexRefusals[scenario]; message != "" {
		if err := output.Encode(map[string]any{"id": 3, "error": map[string]any{"code": -32603, "message": message}}); err != nil {
			t.Fatal(err)
		}
		return
	}
	window := func(minutes, used int) map[string]any {
		return map[string]any{"windowDurationMins": minutes, "usedPercent": used, "resetsAt": time.Now().Add(time.Hour).Unix()}
	}
	limits := map[string]any{"rateLimits": map[string]any{"primary": window(300, 50)}}
	switch scenario {
	case "multiple":
		fmt.Fprintln(os.Stdout, `{"method":"account/updated","params":{"authMode":"chatgpt","reason":"workspaceRoutingReady"}}`)
		limits["rateLimitsByLimitId"] = map[string]any{
			"CODEX":       map[string]any{"primary": window(300, 0), "secondary": window(10080, 23)},
			"codex-other": map[string]any{"primary": window(120, 25)},
		}
	case "missing-reset":
		limits["rateLimits"] = map[string]any{"primary": map[string]any{"windowDurationMins": 300, "usedPercent": 25}}
	case "mismatch-backend":
		limits["accountId"] = "another-account"
		limits["rateLimitResetCredits"] = map[string]any{"availableCount": 1}
	case "changed-after":
		limits["rateLimitResetCredits"] = map[string]any{"availableCount": 1}
	case "inventory", "inventory-only":
		expiry := time.Now().Add(time.Hour).Unix()
		credit := func(id string, expiresAt any) map[string]any {
			return map[string]any{
				"id": id, "status": "available", "resetType": "codexRateLimits",
				"grantedAt": expiry - 86400, "expiresAt": expiresAt,
				"title": "fixture title", "description": "fixture description",
			}
		}
		limits["rateLimitResetCredits"] = map[string]any{
			"availableCount": 4,
			"credits": []any{
				credit("private-later", expiry+3600),
				credit("private-undated", nil),
				credit("private-sooner", expiry),
			},
		}
		if scenario == "inventory-only" {
			delete(limits, "rateLimits")
		}
	case "inventory-zero":
		limits["rateLimitResetCredits"] = map[string]any{"availableCount": 0, "credits": nil}
	case "inventory-count-only":
		limits["rateLimitResetCredits"] = map[string]any{"availableCount": 2, "credits": nil}
	case "inventory-invalid":
		limits["rateLimitResetCredits"] = map[string]any{"availableCount": 1, "credits": "invalid"}
	case "bad-windows":
		limits["rateLimits"] = map[string]any{"primary": window(300, 101), "secondary": map[string]any{"windowDurationMins": 300}}
	}
	reply(3, limits)
	if scenario == "mismatch-backend" {
		return
	}
	read("account/read", 4, checkNoRefresh)
	if scenario == "changed-after" {
		account["userId"] = "another-user"
	}
	reply(4, account)
}
