package quota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/flock"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

const (
	claudeInputLimit   = 64 << 10
	claudeCaptureLimit = 4 << 10
)

var (
	errClaudeInput   = errors.New("invalid_statusline")
	errClaudeScope   = errors.New("transcript_scope_mismatch")
	errClaudeWindows = errors.New("no_quota_windows")
	errClaudeWrite   = errors.New("relay_write_failed")
	errClaudeBusy    = errors.New("relay_busy")
	errClaudeMissing = errors.New("relay_missing")
	errClaudeInvalid = errors.New("relay_invalid")
	errClaudeStale   = errors.New("relay_stale")
	errClaudeSource  = errors.New("relay_scope_mismatch")
)

type claudeUsage struct {
	Used  *float64 `json:"used_percentage"`
	Reset int64    `json:"resets_at"`
}

type claudeReading struct {
	claudeUsage
	Captured time.Time `json:"captured_at"`
}

type claudeCapture struct {
	Source   string         `json:"source"`
	FiveHour *claudeReading `json:"five_hour,omitempty"`
	SevenDay *claudeReading `json:"seven_day,omitempty"`
}

func (u *claudeUsage) reading(at time.Time) *claudeReading {
	if u == nil {
		return nil
	}
	return &claudeReading{claudeUsage: *u, Captured: at.UTC()}
}

func (c claudeCapture) samples(s Source, now time.Time) []meter.Sample {
	var samples []meter.Sample
	for _, window := range [...]struct {
		reading *claudeReading
		period  string
		minutes int64
	}{
		{c.FiveHour, "5h", 300},
		{c.SevenDay, "weekly", 10080},
	} {
		r := window.reading
		if r == nil {
			continue
		}
		if r.Used == nil || r.Reset <= 0 || r.Captured.After(now) {
			return nil
		}
		sample := s.Sample("claude", r.Captured, time.Unix(r.Reset, 0), window.minutes, *r.Used)
		sample.Period = window.period
		sample.Origin = "claude_statusline"
		if !sample.Valid() {
			return nil
		}
		samples = append(samples, sample)
	}
	return samples
}

// ClaudeCaptureTarget identifies the local destination and source scope for a
// Claude Code status line capture.
type ClaudeCaptureTarget struct {
	Dir          string
	Source       Source
	ProjectsRoot string
	Now          time.Time
}

// CaptureClaude records quota from an explicitly configured Claude Code status line.
// The caller must verify the local source binding before passing it to the relay.
func CaptureClaude(dir string, s Source, projectsRoot string, input io.Reader, now time.Time) (string, error) {
	return CaptureClaudeContext(context.Background(), ClaudeCaptureTarget{
		Dir: dir, Source: s, ProjectsRoot: projectsRoot, Now: now,
	}, input)
}

// CaptureClaudeContext records a Claude status line payload while respecting
// context cancellation during stdin reads and before persisting to disk.
func CaptureClaudeContext(ctx context.Context, target ClaudeCaptureTarget, input io.Reader) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !isClaudeSource(target.Dir, target.Source) {
		return "", errClaudeSource
	}
	data, err := readAllContext(ctx, input, claudeInputLimit+1)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", errClaudeInput
	}
	capture, parts, err := parseClaudeCapture(data, target)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := writeClaudeCapture(target.Dir, target.Source, capture, target.Now); err != nil {
		return "", err
	}
	return "Claude " + strings.Join(parts, " | "), nil
}

func parseClaudeCapture(data []byte, target ClaudeCaptureTarget) (claudeCapture, []string, error) {
	var payload struct {
		Transcript string `json:"transcript_path"`
		Limits     struct {
			FiveHour *claudeUsage `json:"five_hour"`
			SevenDay *claudeUsage `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if len(data) > claudeInputLimit || json.Unmarshal(data, &payload) != nil {
		return claudeCapture{}, nil, errClaudeInput
	}
	if !isClaudeTranscript(target.ProjectsRoot, payload.Transcript) {
		return claudeCapture{}, nil, errClaudeScope
	}
	if payload.Limits.FiveHour == nil && payload.Limits.SevenDay == nil {
		return claudeCapture{}, nil, errClaudeWindows
	}
	capture := claudeCapture{
		Source:   target.Source.ID(),
		FiveHour: payload.Limits.FiveHour.reading(target.Now),
		SevenDay: payload.Limits.SevenDay.reading(target.Now),
	}
	samples := capture.samples(target.Source, target.Now)
	if len(samples) == 0 {
		return claudeCapture{}, nil, errClaudeInput
	}
	parts := make([]string, 0, len(samples))
	for _, sample := range samples {
		parts = append(parts, fmt.Sprintf("%s %.1f%%", sample.Period, *sample.Used))
	}
	return capture, parts, nil
}

func readAllContext(ctx context.Context, r io.Reader, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ctx.Done() == nil {
		return io.ReadAll(io.LimitReader(r, limit))
	}
	type readResult struct {
		data []byte
		err  error
	}
	ch := make(chan readResult, 1)
	go func() {
		data, err := io.ReadAll(io.LimitReader(r, limit))
		ch <- readResult{data: data, err: err}
	}()
	select {
	case res := <-ch:
		return res.data, res.err
	case <-ctx.Done():
		if d, ok := r.(interface{ SetReadDeadline(time.Time) error }); ok {
			_ = d.SetReadDeadline(time.Now())
		}
		return nil, ctx.Err()
	}
}

func isClaudeSource(dir string, s Source) bool {
	return dir != "" && s.Client == "claude" && s.Profile != "" && s.Account != "" && s.Subscription != ""
}

func isClaudeTranscript(projectsRoot, transcript string) bool {
	if !filepath.IsAbs(projectsRoot) || !filepath.IsAbs(transcript) {
		return false
	}
	root, err := filepath.EvalSymlinks(projectsRoot)
	if err != nil {
		return false
	}
	target, err := filepath.EvalSymlinks(transcript)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return false
	}
	projects, err := os.OpenRoot(root)
	if err != nil {
		return false
	}
	defer projects.Close()
	inside, err := projects.Stat(rel)
	if err != nil || !inside.Mode().IsRegular() {
		return false
	}
	// Confirm identity as well as path containment, including on Windows volumes
	// that permit differently cased directory names.
	outside, err := os.Stat(target)
	return err == nil && os.SameFile(inside, outside)
}

func claudeRelayDir(dir string) string {
	return filepath.Join(dir, "quota-relay")
}

func writeClaudeCapture(dir string, s Source, capture claudeCapture, now time.Time) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errClaudeWrite
	}
	relay := claudeRelayDir(dir)
	if err := claudePrivateDir(relay, true); err != nil {
		return errClaudeWrite
	}

	file := filepath.Join(relay, capture.Source+".json")
	lock := flock.New(file+".lock", flock.SetPermissions(0600))
	defer lock.Close()
	ok, err := lock.TryLock()
	if err != nil {
		return errClaudeWrite
	}
	if !ok {
		return errClaudeBusy
	}
	if previous, err := loadClaudeCapture(file, s); err == nil && len(previous.samples(s, now)) > 0 {
		five := retainedClaudeReading(previous.FiveHour, capture.FiveHour)
		week := retainedClaudeReading(previous.SevenDay, capture.SevenDay)
		if five == previous.FiveHour && week == previous.SevenDay {
			return nil
		}
		capture.FiveHour, capture.SevenDay = five, week
	}
	data, err := json.Marshal(capture)
	if err != nil {
		return errClaudeWrite
	}
	tmp, err := createClaudeTemp(relay)
	if err != nil {
		return errClaudeWrite
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if errors.Join(err, tmp.Sync(), tmp.Close()) != nil || os.Rename(tmp.Name(), file) != nil {
		return errClaudeWrite
	}
	return nil
}

func retainedClaudeReading(previous, incoming *claudeReading) *claudeReading {
	// Concurrent sessions can redraw older status lines out of order. A
	// lower counter is not evidence of a new cycle without a later reset.
	if incoming == nil || previous != nil && (incoming.Reset < previous.Reset || incoming.Reset == previous.Reset && *incoming.Used <= *previous.Used) {
		return previous
	}
	return incoming
}

func loadClaudeCapture(file string, s Source) (claudeCapture, error) {
	var capture claudeCapture
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return capture, errClaudeMissing
	}
	if err != nil || !info.Mode().IsRegular() || !claudePrivateMode(info) || info.Size() > claudeCaptureLimit {
		return capture, errClaudeInvalid
	}
	r, err := openClaudeCapture(file)
	if err != nil {
		return capture, errClaudeInvalid
	}
	defer r.Close()
	// A concurrent atomic replacement is safe: both the old and new files
	// contain a complete capture, so validate the file we actually opened.
	opened, err := r.Stat()
	if err != nil || !opened.Mode().IsRegular() || !claudePrivateMode(opened) {
		return capture, errClaudeInvalid
	}
	data, err := io.ReadAll(io.LimitReader(r, claudeCaptureLimit+1))
	if err != nil || len(data) > claudeCaptureLimit || json.Unmarshal(data, &capture) != nil {
		return capture, errClaudeInvalid
	}
	if capture.Source != s.ID() {
		return capture, errClaudeSource
	}
	return capture, nil
}

// ReadClaude returns fresh windows from the last valid capture with its original timestamps.
func ReadClaude(dir string, s Source, now time.Time) Result {
	if !isClaudeSource(dir, s) {
		return Result{Code: errClaudeSource.Error()}
	}
	relay := claudeRelayDir(dir)
	if err := claudePrivateDir(relay, false); errors.Is(err, os.ErrNotExist) {
		return Result{Code: errClaudeMissing.Error()}
	} else if err != nil {
		return Result{Code: errClaudeInvalid.Error()}
	}
	capture, err := loadClaudeCapture(filepath.Join(relay, s.ID()+".json"), s)
	if err != nil {
		return Result{Code: err.Error()}
	}
	samples := capture.samples(s, now)
	if len(samples) == 0 {
		return Result{Code: errClaudeInvalid.Error()}
	}
	result := Result{Samples: freshClaude(samples, now)}
	if len(result.Samples) == 0 {
		result.Code = errClaudeStale.Error()
	}
	return result
}

func freshClaude(samples []meter.Sample, now time.Time) []meter.Sample {
	return slices.DeleteFunc(samples, func(sample meter.Sample) bool {
		return now.Sub(sample.AsOf) > meter.WindowTTL || !now.Before(sample.Reset)
	})
}
