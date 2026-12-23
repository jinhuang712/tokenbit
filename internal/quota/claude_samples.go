package quota

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// The claude-super-statusline plugin keeps what Claude Code last told the
// status line of each session. Its quota is as good as the one that a relay
// gets, so a machine with the plugin needs no relay.

const (
	claudeSampleLimit = 256 << 10
	claudeLoginLimit  = 4 << 20
	claudeTailLimit   = 1 << 20
)

func claudeSampleFolder(home string) string {
	return filepath.Join(home, "plugins", "claude-super-statusline", "samples")
}

// hasClaudeSamples reports that the plugin is there, whatever it has read.
func hasClaudeSamples(projects string) bool {
	info, err := os.Stat(claudeSampleFolder(filepath.Dir(projects)))
	return err == nil && info.IsDir()
}

// claudeSamples is the newest quota among the sessions that were in use
// within the life of a reading. An older one may be of another login, since
// the record of a login does not say since when it holds.
func claudeSamples(projects string, s Source, now time.Time) []meter.Sample {
	home := filepath.Dir(projects)
	if s.Account = claudeOrganization(home); s.Account == "" {
		return nil
	}
	folder, err := os.OpenRoot(claudeSampleFolder(home))
	if err != nil {
		return nil
	}
	defer func() { _ = folder.Close() }()
	files, err := fs.Glob(folder.FS(), "*.json")
	if err != nil {
		return nil
	}
	var newest claudeCapture
	for _, file := range files {
		if capture, ok := readClaudeSample(folder, file, projects); ok && len(capture.samples(s, now)) > 0 {
			newest.add(capture, now)
		}
	}
	return freshClaude(newest.samples(s, now), now)
}

// add takes over the windows that were read within the life of a reading.
func (c *claudeCapture) add(more claudeCapture, now time.Time) {
	live := func(r *claudeReading) *claudeReading {
		if r == nil || now.Sub(r.Captured) > meter.WindowTTL {
			return nil
		}
		return r
	}
	c.FiveHour = retainedClaudeReading(c.FiveHour, live(more.FiveHour))
	c.SevenDay = retainedClaudeReading(c.SevenDay, live(more.SevenDay))
}

// readClaudeSample takes the quota of one session. A status line is drawn
// again without a new answer, so the reading is as old as the last answer.
func readClaudeSample(folder *os.Root, file, projects string) (claudeCapture, bool) {
	var sample struct {
		At      int64 `json:"capturedAt"`
		Payload struct {
			Transcript string `json:"transcript_path"`
			Limits     struct {
				FiveHour *claudeUsage `json:"five_hour"`
				SevenDay *claudeUsage `json:"seven_day"`
			} `json:"rate_limits"`
		} `json:"payload"`
	}
	examples := strings.HasPrefix(file, "fixture-") // of the plugin itself
	if examples || !readSmallJSON(folder, file, claudeSampleLimit, &sample) {
		return claudeCapture{}, false
	}
	at := lastClaudeAnswer(projects, sample.Payload.Transcript)
	if at.IsZero() || at.After(time.UnixMilli(sample.At)) {
		return claudeCapture{}, false // the status line is older than the answer
	}
	limits := sample.Payload.Limits
	return claudeCapture{FiveHour: limits.FiveHour.reading(at), SevenDay: limits.SevenDay.reading(at)}, true
}

// lastClaudeAnswer looks for it at the end of a transcript, which also gets
// lines that tell nothing about the quota.
func lastClaudeAnswer(projects, transcript string) time.Time {
	tail, err := claudeTail(projects, transcript)
	if err != nil {
		return time.Time{}
	}
	for _, line := range slices.Backward(bytes.Split(tail, []byte("\n"))) {
		var entry struct {
			Type string    `json:"type"`
			At   time.Time `json:"timestamp"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.Type == "assistant" && !entry.At.IsZero() {
			return entry.At
		}
	}
	return time.Time{}
}

// claudeTail reads the end of a transcript, and of nothing outside projects.
func claudeTail(projects, transcript string) ([]byte, error) {
	inside, err := filepath.Rel(projects, transcript)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(projects)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(inside)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.NewSectionReader(f, max(0, info.Size()-claudeTailLimit), claudeTailLimit))
}

// claudeOrganization names the organization that Claude Code is logged in to
// as the history of Claude Desktop does, so that both are one account.
func claudeOrganization(home string) string {
	// The record stands beside the usual folder, and inside one of its own.
	for _, at := range [...]struct{ folder, file string }{
		{home, ".claude.json"}, {filepath.Dir(home), filepath.Base(home) + ".json"},
	} {
		var login struct {
			Account struct {
				Organization string `json:"organizationUuid"`
			} `json:"oauthAccount"`
		}
		folder, err := os.OpenRoot(at.folder)
		if err != nil {
			continue
		}
		read := readSmallJSON(folder, at.file, claudeLoginLimit, &login)
		_ = folder.Close()
		if read && login.Account.Organization != "" {
			return "org-" + meter.Hash(strings.ToLower(login.Account.Organization))
		}
	}
	return ""
}

func readSmallJSON(folder *os.Root, file string, limit int64, into any) bool {
	f, err := folder.Open(file)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	return err == nil && int64(len(data)) <= limit && json.Unmarshal(data, into) == nil
}
