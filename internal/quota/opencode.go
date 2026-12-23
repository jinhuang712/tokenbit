package quota

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/adapter"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

const (
	OpenCodeLogin           = "go-local"  // legacy auth.json grant
	OpenCodeActive          = "go-active" // active OpenCode 2 connection
	goUsageURL              = "https://opencode.ai/inference/go/v1/usage"
	goUsageBodyLimit        = 64 << 10
	goErrorDrainSize        = 4 << 10
	maxGoRetryAfter         = 10 * 365 * 24 * time.Hour
	goResponseHeaderTimeout = 12 * time.Second
	goMaxIdleConns          = 8
	goMaxIdleConnsPerHost   = 4
	goMaxConnsPerHost       = 8
)

var (
	goKeyEnv         = regexp.MustCompile(`^TOKENBIT_GO_KEY(_[A-Z0-9][A-Z0-9_]*)?$`)
	goBearer         = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)
	goUsageTransport = newGoUsageTransport()
)

func newGoUsageTransport() *http.Transport {
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = base.Clone()
	} else {
		tr = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	tr.ForceAttemptHTTP2 = true
	tr.IdleConnTimeout = 90 * time.Second
	tr.ResponseHeaderTimeout = goResponseHeaderTimeout
	tr.MaxIdleConns = goMaxIdleConns
	tr.MaxIdleConnsPerHost = goMaxIdleConnsPerHost
	tr.MaxConnsPerHost = goMaxConnsPerHost
	tr.MaxResponseHeaderBytes = goUsageBodyLimit
	return tr
}

// ValidKeyEnv restricts lookups to environment variables dedicated to this adapter.
func ValidKeyEnv(name string) bool {
	return goKeyEnv.MatchString(name)
}

func readGoKey(s Source, lookup func(string) string) (key, code string) {
	if !ValidKeyEnv(s.KeyEnv) {
		return "", "invalid_key_env"
	}
	key = lookup(s.KeyEnv)
	if key == "" {
		return "", "missing_key"
	}
	if !goBearer.MatchString(key) {
		return "", "invalid_key"
	}
	return key, ""
}

// UsesOpenCodeLogin identifies the grant for the saved OpenCode Go login.
func (s Source) UsesOpenCodeLogin() bool {
	return s.Client == "opencode" && s.Subscription == "opencode-go" && (s.Account == OpenCodeLogin || s.Account == OpenCodeActive) && s.KeyEnv == ""
}

func goCredential(ctx context.Context, s Source, profilePath string, lookup func(string) string) (key, code string) {
	if s.UsesOpenCodeLogin() {
		if s.Account == OpenCodeActive {
			var err error
			key, err = adapter.ActiveGoKey(ctx, profilePath)
			if err != nil || ctx.Err() != nil {
				return "", commandFailure(ctx, "go_snapshot_unavailable")
			}
			if !goBearer.MatchString(key) {
				return "", "go_active_unavailable"
			}
		} else {
			key = readGoLogin(profilePath)
		}
		if key == "" {
			return "", "go_login_missing"
		}
		return key, ""
	}
	return readGoKey(s, lookup)
}

func goKeyFingerprint(key string) string {
	return meter.Hash("tokenbit|opencode-go|credential|" + key)
}

// GoKeyFingerprint identifies the current credential for a local source pin.
func GoKeyFingerprint(ctx context.Context, s Source, profilePath string) (fingerprint, code string) {
	key, code := goCredential(ctx, s, profilePath, os.Getenv)
	if code != "" {
		return "", code
	}
	return goKeyFingerprint(key), ""
}

// OpenCode reads the usage of an explicitly configured OpenCode Go source.
func OpenCode(ctx context.Context, s Source, profilePath, pin string) Result {
	return (goClient{lookup: os.Getenv, transport: goUsageTransport, now: time.Now}).read(ctx, s, profilePath, pin)
}

type goClient struct {
	lookup    func(string) string
	transport http.RoundTripper
	now       func() time.Time
}

func (c goClient) read(ctx context.Context, s Source, profilePath, pin string) Result {
	if s.UsesOpenCodeLogin() && pin == "" {
		return Result{Code: "credential_changed"}
	}
	key, code := goCredential(ctx, s, profilePath, c.lookup)
	if code != "" {
		return Result{Code: code}
	}
	result := Result{Subject: goKeyFingerprint(key)}
	if pin != "" && result.Subject != pin {
		return Result{Code: "credential_changed"}
	}
	resp, err := c.sendUsageRequest(ctx, key)
	if err != nil {
		result.Code = commandFailure(ctx, "network_error")
		return result
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, goErrorDrainSize))
		_ = resp.Body.Close()
	}()
	applyGoUsageResponse(&result, resp, s, c.now())
	return result
}

func (c goClient) sendUsageRequest(ctx context.Context, key string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, goUsageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{
		Transport: c.transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client.Do(req)
}

func applyGoUsageResponse(result *Result, resp *http.Response, s Source, now time.Time) {
	switch resp.StatusCode {
	case http.StatusOK:
		result.Samples, result.Code = readGoUsage(resp.Body, s, now)
	case http.StatusUnauthorized:
		result.Code = "unauthorized"
	case http.StatusForbidden:
		result.Code = "not_entitled"
	case http.StatusTooManyRequests:
		result.Code = "rate_limited"
		result.RetryAfter = goRetryAfter(resp.Header.Get("Retry-After"), now)
	case http.StatusServiceUnavailable:
		result.Code = "http_error"
		result.RetryAfter = goRetryAfter(resp.Header.Get("Retry-After"), now)
	default:
		result.Code = "http_error"
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			result.Code = "redirect"
		}
	}
}

type goWindowSpec struct {
	field   string
	period  string
	minutes int64
}

var goWindowSpecs = [3]goWindowSpec{
	{"rolling", "5h", 300},
	{"weekly", "weekly", 10080},
	{"monthly", "monthly", 44640},
}

func readGoUsage(body io.Reader, s Source, at time.Time) ([]meter.Sample, string) {
	data, err := io.ReadAll(io.LimitReader(body, goUsageBodyLimit+1))
	if err != nil || len(data) > goUsageBodyLimit {
		return nil, "invalid_response"
	}
	var payload struct {
		Usage map[string]json.RawMessage `json:"usage"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return nil, "invalid_response"
	}
	var samples []meter.Sample
	for _, spec := range goWindowSpecs {
		if sample, ok := parseGoWindow(payload.Usage[spec.field], s, at, spec); ok {
			samples = append(samples, sample)
		}
	}
	switch len(samples) {
	case 0:
		return nil, "invalid_response"
	case len(goWindowSpecs):
		return samples, ""
	default:
		return samples, "partial_response"
	}
}

func parseGoWindow(raw json.RawMessage, s Source, at time.Time, spec goWindowSpec) (meter.Sample, bool) {
	var reading struct {
		Status string    `json:"status"`
		Used   *float64  `json:"percent"`
		Reset  time.Time `json:"resetsAt"`
	}
	if json.Unmarshal(raw, &reading) != nil || reading.Used == nil {
		return meter.Sample{}, false
	}
	if reading.Status != "ok" && (reading.Status != "rate-limited" || *reading.Used != 100) {
		return meter.Sample{}, false
	}
	sample := s.Sample("go", at, reading.Reset, spec.minutes, *reading.Used)
	sample.Period = spec.period
	// Before the first request the endpoint returns a moving 5-hour reset.
	sample.Fixed = !reading.Reset.IsZero() && (spec.field != "rolling" || *reading.Used > 0)
	return sample, sample.Valid()
}

func goRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseUint(value, 10, 64); err == nil {
		const maxSeconds = uint64(maxGoRetryAfter / time.Second)
		return time.Duration(min(seconds, maxSeconds)) * time.Second
	}
	if then, err := http.ParseTime(value); err == nil {
		return min(max(then.Sub(now), 0), maxGoRetryAfter)
	}
	return 0
}
