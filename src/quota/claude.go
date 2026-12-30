package quota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/flock"

	"github.com/jinhuang712/tokenbit/src/meter"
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
	errClaudeCache   = errors.New("claude_cache_stale")
)

type claudeUsage struct {
	Used  *float64 `json:"used_percentage"`
	Reset int64    `json:"resets_at"`
}

type claudeReading struct {
	claudeUsage
	Captured time.Time `json:"captured_at"`
	// AnsweredAt is the time of the latest answer that told of the window, zero
	// where none is known. A counter that rises after it moves only Captured.
	AnsweredAt time.Time `json:"answered_at,omitzero"`
}

type claudeCapture struct {
	Source string `json:"source"`
	// Organization is the hashed login that all of its windows were read
	// under, empty where that is not known.
	Organization string `json:"organization,omitempty"`
	// SwitchedAt is the first answer of that login, if it is known to have
	// taken over from another one. What was answered before is not of it.
	SwitchedAt time.Time      `json:"switched_at,omitzero"`
	FiveHour   *claudeReading `json:"five_hour,omitempty"`
	SevenDay   *claudeReading `json:"seven_day,omitempty"`
}

func (u *claudeUsage) UnmarshalJSON(data []byte) error {
	var window struct {
		Used  *float64    `json:"used_percentage"`
		Reset claudeReset `json:"resets_at"`
	}
	if err := json.Unmarshal(data, &window); err != nil {
		return err
	}
	u.Used, u.Reset = window.Used, int64(window.Reset)
	return nil
}

// UnmarshalJSON also reads the times, which the one of the usage would hide.
func (r *claudeReading) UnmarshalJSON(data []byte) error {
	var reading struct {
		Captured   time.Time `json:"captured_at"`
		AnsweredAt time.Time `json:"answered_at"`
	}
	if err := errors.Join(json.Unmarshal(data, &r.claudeUsage), json.Unmarshal(data, &reading)); err != nil {
		return err
	}
	r.Captured, r.AnsweredAt = reading.Captured, reading.AnsweredAt
	return nil
}

// claudeReset is in Unix seconds, however the status line wrote it down.
type claudeReset int64

func (r *claudeReset) UnmarshalJSON(data []byte) error {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	switch value := value.(type) {
	case nil:
		*r = 0
	case float64: // exact for every second that matters
		if math.Abs(value) >= 1<<53 {
			return errClaudeInput
		}
		*r = claudeReset(value)
	case string:
		at, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return errClaudeInput
		}
		*r = claudeReset(at.Unix())
	default:
		return errClaudeInput
	}
	return nil
}

func (u *claudeUsage) reading(at time.Time) *claudeReading {
	if u == nil {
		return nil
	}
	return &claudeReading{claudeUsage: *u, Captured: at.UTC()}
}

// populated reports a window that says something. One that is about to begin
// anew has no percentage or no later reset for a while.
func (r *claudeReading) populated() bool {
	return r != nil && r.Used != nil && r.Reset > 0 && time.Unix(r.Reset, 0).After(r.Captured)
}

// corrupt reports a value that no window can have, which discredits whatever
// came with it.
func (r *claudeReading) corrupt(now time.Time, minutes int64) bool {
	if r.Captured.IsZero() || r.Captured.After(now) || r.AnsweredAt.After(now) || r.Used != nil && !(*r.Used >= 0 && *r.Used <= 100) {
		return true
	}
	return r.Reset > r.Captured.Add(time.Duration(minutes+1)*time.Minute).Unix()
}

// populated leaves out the windows that say nothing for the moment.
func (c claudeCapture) populated() claudeCapture {
	for _, window := range [...]**claudeReading{&c.FiveHour, &c.SevenDay} {
		if !(*window).populated() {
			*window = nil
		}
	}
	return c
}

// samples are the populated windows, and none of a capture that is corrupt.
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
		if r.corrupt(now, window.minutes) {
			return nil
		}
		if !r.populated() {
			continue
		}
		sample := s.Sample("claude", r.Captured, time.Unix(r.Reset, 0), window.minutes, *r.Used)
		sample.Period = window.period
		sample.Origin = "claude_statusline"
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
	Now          time.Time // when the status line was drawn, zero for when its input ends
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
	if target.Now.IsZero() {
		target.Now = time.Now().UTC()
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
	capture.Organization = claudeOrganization(filepath.Dir(target.ProjectsRoot))
	at := lastClaudeAnswer(target.ProjectsRoot, payload.Transcript, target.Now)
	return capture.populated().answered(at), parts, nil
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

func claudeRelayDir(dir string) string {
	return filepath.Join(dir, "quota-relay")
}

func writeClaudeCapture(dir string, s Source, capture claudeCapture, now time.Time) error {
	relay := claudeRelayDir(dir)
	if os.MkdirAll(dir, 0700) != nil || claudePrivateDir(relay, true) != nil {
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
	previous, err := loadClaudeCapture(file, s)
	now = previous.caughtUp(now)
	if err == nil && len(previous.samples(s, now)) > 0 {
		merged := capture.after(previous.populated(), now)
		if merged == previous || len(merged.readings()) == 0 {
			return nil // what is on record has ended, and still says when
		}
		capture = merged
	}
	return saveClaudeCapture(relay, file, capture)
}

func saveClaudeCapture(relay, file string, capture claudeCapture) error {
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
	result, _ := readClaudeRelay(dir, s, now)
	return result
}

// readClaudeRelay also names the login that the capture was read under, as far
// as that is known.
func readClaudeRelay(dir string, s Source, now time.Time) (result Result, organization string) {
	if !isClaudeSource(dir, s) {
		return Result{Code: errClaudeSource.Error()}, ""
	}
	relay := claudeRelayDir(dir)
	if err := claudePrivateDir(relay, false); errors.Is(err, os.ErrNotExist) {
		return Result{Code: errClaudeMissing.Error()}, ""
	} else if err != nil {
		return Result{Code: errClaudeInvalid.Error()}, ""
	}
	capture, err := loadClaudeCapture(filepath.Join(relay, s.ID()+".json"), s)
	if err != nil {
		return Result{Code: err.Error()}, ""
	}
	samples := capture.samples(s, now)
	if len(samples) == 0 {
		return Result{Code: errClaudeInvalid.Error()}, ""
	}
	result = Result{Samples: freshClaude(samples, now)}
	if len(result.Samples) == 0 {
		result.Code = errClaudeStale.Error()
	}
	return result, capture.Organization
}

func freshClaude(samples []meter.Sample, now time.Time) []meter.Sample {
	return slices.DeleteFunc(samples, func(sample meter.Sample) bool {
		return !sample.Fresh(now)
	})
}
