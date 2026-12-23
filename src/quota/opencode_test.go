package quota

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type goFixtureTransport func(*http.Request) (*http.Response, error)

func (f goFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

var (
	goFixtureTime   = time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	goFixtureSource = Source{
		Client:       "opencode",
		Profile:      "local-profile",
		Account:      "local-account",
		Subscription: "local-subscription",
		KeyEnv:       "TOKENBIT_GO_KEY_WORK_2",
	}
)

const goFixtureKey = "example.fixture-token"

func goFixtureRequest(t *testing.T, status int, header http.Header, body string) Result {
	t.Helper()
	requests := 0
	transport := goFixtureTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != http.MethodGet || req.URL.String() != "https://opencode.ai/inference/go/v1/usage" || req.Body != nil {
			t.Fatalf("unexpected fixture request: %s %s", req.Method, req.URL)
		}
		if req.Header.Get("Authorization") != "Bearer "+goFixtureKey {
			t.Fatal("fixture request did not use the specified key")
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	lookup := func(name string) string {
		if name != goFixtureSource.KeyEnv {
			t.Fatalf("unexpected credential lookup: %s", name)
		}
		return goFixtureKey
	}
	result := (goClient{lookup: lookup, transport: transport, now: func() time.Time { return goFixtureTime }}).read(t.Context(), goFixtureSource, "", "")
	if requests != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
	return result
}

func TestOpenCodeUsage(t *testing.T) {
	const body = `{"usage":{
		"rolling":{"status":"ok","percent":30,"resetsAt":"2026-11-21T23:00:00.000+08:00"},
		"weekly":{"status":"rate-limited","percent":100,"resetsAt":"2026-11-23T00:00:00.000Z"},
		"monthly":{"status":"ok","percent":50,"resetsAt":"2026-12-01T00:00:00.000Z"}
	}, "unrecognized": "ignored"}`
	result := goFixtureRequest(t, http.StatusOK, nil, body)
	if result.Code != "" || len(result.Samples) != 3 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Subject == "" || result.Subject == goFixtureKey ||
		result.Subject != goKeyFingerprint(goFixtureKey) || result.Subject == goKeyFingerprint("rotated.fixture-token") {
		t.Fatal("the subject should identify the credential actually used")
	}
	expected := []struct {
		period  string
		minutes int64
		used    float64
		reset   string
	}{
		{"5h", 300, 30, "2026-11-21T15:00:00Z"},
		{"weekly", 10080, 100, "2026-11-23T00:00:00Z"},
		{"monthly", 44640, 50, "2026-12-01T00:00:00Z"},
	}
	for i, got := range result.Samples {
		want := expected[i]
		if got.Period != want.period || got.Minutes != want.minutes || *got.Used != want.used ||
			got.Reset.Format(time.RFC3339) != want.reset || !got.Fixed || got.AsOf != goFixtureTime ||
			got.Pool != "go" || got.Client != goFixtureSource.Client || got.Profile != goFixtureSource.Profile ||
			got.Account != goFixtureSource.Account || got.Subscription != goFixtureSource.Subscription || !got.Valid() {
			t.Errorf("unexpected %s reading: %+v", want.period, got)
		}
	}
}

func TestOpenCodePartialUsage(t *testing.T) {
	const body = `{"usage":{
		"rolling":{"status":"ok","percent":0,"resetsAt":"2026-11-21T17:00:00Z"},
		"weekly":{"status":"future-status","percent":7,"resetsAt":"2026-11-23T00:00:00Z"},
		"monthly":{"status":"ok","resetsAt":"private-provider-value"}
	}}`
	got := goFixtureRequest(t, http.StatusOK, nil, body)
	if got.Code != "partial_response" || len(got.Samples) != 1 || got.Samples[0].Fixed || *got.Samples[0].Used != 0 {
		t.Fatalf("unexpected partial usage: %+v", got)
	}

	const noRolling = `{"usage":{"weekly":{"status":"ok","percent":0,"resetsAt":"2026-11-23T00:00:00Z"}}}`
	got = goFixtureRequest(t, http.StatusOK, nil, noRolling)
	if got.Code != "partial_response" || len(got.Samples) != 1 || !got.Samples[0].Fixed || *got.Samples[0].Used != 0 {
		t.Fatalf("unexpected weekly usage: %+v", got)
	}
}

func TestOpenCodeInvalidUsage(t *testing.T) {
	for name, body := range map[string]string{
		"absent":    `{"subscription":"provider-private-id"}`,
		"ambiguous": `{"usage":{"rolling":{"status":"rate-limited","percent":20,"resetsAt":"2026-11-21T17:00:00Z"}}}`,
		"expired":   `{"usage":{"rolling":{"status":"ok","percent":20,"resetsAt":"2026-11-21T12:00:00Z"}}}`,
		"range":     `{"usage":{"weekly":{"status":"ok","percent":120,"resetsAt":"2026-11-23T00:00:00Z"}}}`,
		"null":      `{"usage":{"rolling":null}}`,
		"trailing":  `{"usage":{}} {}`,
		"oversize":  strings.Repeat(" ", goUsageBodyLimit) + `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			got := goFixtureRequest(t, http.StatusOK, nil, body)
			if got.Code != "invalid_response" || len(got.Samples) != 0 {
				t.Fatalf("unexpected result: %+v", got)
			}
		})
	}
}

func TestOpenCodeHTTPFailure(t *testing.T) {
	const body = `{"message":"private-provider-path or credential"}`
	for _, test := range []struct {
		status int
		header http.Header
		code   string
		retry  time.Duration
	}{
		{http.StatusTemporaryRedirect, http.Header{"Location": {"https://invalid.example/private"}}, "redirect", 0},
		{http.StatusFound, http.Header{"Location": {"/same-host-but-another-route"}}, "redirect", 0},
		{http.StatusUnauthorized, nil, "unauthorized", 0},
		{http.StatusForbidden, nil, "not_entitled", 0},
		{http.StatusTooManyRequests, http.Header{"Retry-After": {"99"}}, "rate_limited", 99 * time.Second},
		{http.StatusTooManyRequests, http.Header{"Retry-After": {goFixtureTime.Add(time.Minute).Format(http.TimeFormat)}}, "rate_limited", time.Minute},
		{http.StatusTooManyRequests, http.Header{"Retry-After": {goFixtureTime.Add(-time.Minute).Format(http.TimeFormat)}}, "rate_limited", 0},
		{http.StatusTooManyRequests, http.Header{"Retry-After": {"private-provider-value"}}, "rate_limited", 0},
		{http.StatusServiceUnavailable, http.Header{"Retry-After": {"30"}}, "http_error", 30 * time.Second},
		{http.StatusBadGateway, nil, "http_error", 0},
	} {
		got := goFixtureRequest(t, test.status, test.header, body)
		if got.Code != test.code || got.RetryAfter != test.retry || len(got.Samples) != 0 {
			t.Errorf("HTTP %d: unexpected result: %+v", test.status, got)
		}
	}
}

func TestOpenCodeSanitizesTransportError(t *testing.T) {
	transport := goFixtureTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("private-provider-path or credential")
	})
	got := (goClient{lookup: func(string) string { return goFixtureKey }, transport: transport, now: time.Now}).read(t.Context(), goFixtureSource, "", "")
	if got.Code != "network_error" || len(got.Samples) != 0 {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestOpenCodeDedicatedKeyEnvironment(t *testing.T) {
	for _, name := range []string{"TOKENBIT_GO_KEY", "TOKENBIT_GO_KEY_PRIMARY", "TOKENBIT_GO_KEY_2_WORK"} {
		if !ValidKeyEnv(name) {
			t.Errorf("rejected dedicated credential slot %q", name)
		}
	}

	for _, name := range []string{"", "OPENCODE_API_KEY", "TOKENBIT_GO_KEY_", "TOKENBIT_GO_KEY_team", "TOKENBIT_GO_KEY_FAKE/FILE", "TOKENBIT_GO_KEY\n"} {
		_, code := readGoKey(Source{KeyEnv: name}, func(string) string {
			t.Fatalf("read from invalid credential slot %q", name)
			return ""
		})
		if code != "invalid_key_env" {
			t.Errorf("invalid credential slot %q: got %q", name, code)
		}
	}

	transport := goFixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent a request without a valid credential")
		return nil, nil
	})
	for key, code := range map[string]string{"": "missing_key", "bad\nheader": "invalid_key"} {
		got := (goClient{lookup: func(string) string { return key }, transport: transport, now: time.Now}).read(context.Background(), goFixtureSource, "", "")
		if got.Code != code || got.Subject != "" || len(got.Samples) != 0 {
			t.Errorf("unexpected credential failure: %+v", got)
		}
	}
}

func TestOpenCodeRetryCapAndUnreportedReset(t *testing.T) {
	if got := goRetryAfter("172800", goFixtureTime); got != 48*time.Hour {
		t.Fatalf("48h Retry-After shortened: got %v, want 48h", got)
	}
	if got := goRetryAfter("999999999999999", goFixtureTime); got != maxGoRetryAfter {
		t.Fatalf("overflow Retry-After cap = %v, want %v", got, maxGoRetryAfter)
	}
	monthLater := goFixtureTime.Add(30 * 24 * time.Hour).Format(http.TimeFormat)
	if got := goRetryAfter(monthLater, goFixtureTime); got != 30*24*time.Hour {
		t.Fatalf("30d HTTP-date Retry-After = %v, want 720h", got)
	}
	const noReset = `{"usage":{"weekly":{"status":"ok","percent":25}}}`
	got := goFixtureRequest(t, http.StatusOK, nil, noReset)
	if got.Code != "partial_response" || len(got.Samples) != 1 || got.Samples[0].Fixed || !got.Samples[0].Reset.IsZero() {
		t.Fatalf("missing resetsAt marked Fixed=true: %+v", got)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	transport := goFixtureTransport(func(req *http.Request) (*http.Response, error) {
		return nil, req.Context().Err()
	})
	if res := (goClient{lookup: func(string) string { return goFixtureKey }, transport: transport, now: time.Now}).read(canceled, goFixtureSource, "", ""); res.Code != "canceled" {
		t.Fatalf("canceled request code = %q, want canceled", res.Code)
	}
}
