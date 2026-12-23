package quota

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// Agy does not return a billing identity. The account key denotes the live
// CLI slot only, never an inferred Google subscription owner.
const (
	CurrentAgy         = "agy-current"
	agyFiveHourMinutes = 300
	agyWeeklyMinutes   = 10080
)

type boundedOutput struct{ data bytes.Buffer }

func (b *boundedOutput) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 1<<20 {
		return 0, errors.New("response too large")
	}
	return b.data.Write(p)
}

func Antigravity(ctx context.Context, s Source) Result {
	if s.Client != "antigravity-cli" || s.Account != CurrentAgy {
		return Result{Code: "identity_unavailable"}
	}
	if runtime.GOOS != "darwin" {
		return Result{Code: "unsupported_platform"}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	run := func(help bool, args ...string) ([]byte, error) {
		cmd, clean, err := command(ctx, "agy", args...)
		if err != nil {
			return nil, err
		}
		defer clean()
		var out boundedOutput
		cmd.Stdout = &out
		if help {
			cmd.Stderr = &out
		}
		err = cmd.Run()
		return out.data.Bytes(), err
	}
	// Reject old releases that might treat an unknown subcommand as a prompt.
	help, err := run(true, "--help")
	if err != nil {
		return Result{Code: commandFailure(ctx, "provider_unavailable")}
	}
	if !strings.Contains(strings.Join(strings.Fields(string(help)), " "), "usage Show account quota usage") {
		return Result{Code: "usage_unavailable"}
	}
	data, err := run(false, "usage", "--json")
	if err != nil || ctx.Err() != nil {
		return Result{Code: commandFailure(ctx, "provider_error")}
	}
	return parseAgy(data, s, time.Now().UTC())
}

type agyBucket struct {
	Name, Window string
	Remaining    *float64 `json:"remaining_fraction"`
	Reset        string   `json:"reset_time"`
}

func parseAgy(data []byte, s Source, at time.Time) Result {
	var response struct {
		Command struct {
			Name string
			Data struct {
				Groups []struct {
					Name    string
					Buckets []agyBucket
				}
			}
		}
	}
	if json.Unmarshal(data, &response) != nil || strings.TrimPrefix(response.Command.Name, "/") != "usage" || s.Account != CurrentAgy {
		return Result{Code: "invalid_response"}
	}
	var result Result
	seen := map[string]bool{}
	for _, g := range response.Command.Data.Groups {
		pool := agyPoolName(g.Name)
		if pool == "" {
			result.Code = "partial_response"
			continue
		}
		for _, b := range g.Buckets {
			sample, ok := parseAgyBucket(b, s, pool, at, seen)
			if !ok {
				result.Code = "partial_response"
				continue
			}
			result.Samples = append(result.Samples, sample)
		}
	}
	if len(result.Samples) == 0 {
		result.Code = "no_windows"
	}
	return result
}

func agyPoolName(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "gemini models":
		return "gemini"
	case "claude and gpt models":
		return "claude-gpt"
	default:
		return ""
	}
}

func agyWindowSpec(b agyBucket) (period string, minutes int64) {
	switch {
	case b.Window == "weekly" || strings.HasPrefix(b.Name, "Weekly Limit"):
		return "weekly", agyWeeklyMinutes
	case b.Window == "five_hour" || strings.HasPrefix(b.Name, "Five Hour Limit"):
		return "5h", agyFiveHourMinutes
	default:
		return "", 0
	}
}

func parseAgyBucket(b agyBucket, s Source, pool string, at time.Time, seen map[string]bool) (meter.Sample, bool) {
	period, minutes := agyWindowSpec(b)
	if b.Remaining == nil || *b.Remaining < 0 || *b.Remaining > 1 || minutes == 0 || seen[pool+period] {
		return meter.Sample{}, false
	}
	reset, err := time.Parse(time.RFC3339, b.Reset)
	sample := s.Sample(pool, at, reset, minutes, 100*(1-*b.Remaining))
	sample.Fixed = false
	sample.Period = period
	if (b.Reset != "" && err != nil) || !sample.Valid() {
		return meter.Sample{}, false
	}
	seen[pool+period] = true
	return sample, true
}
