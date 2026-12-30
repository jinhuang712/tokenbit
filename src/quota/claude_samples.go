package quota

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// The claude-super-statusline plugin keeps what Claude Code last told the
// status line of each session. Its quota is as good as the one that a relay
// gets, so a machine with the plugin needs no relay.

const claudeSampleLimit = 256 << 10

func claudeSampleFolder(home string) string {
	return filepath.Join(home, "plugins", "claude-super-statusline", "samples")
}

// hasClaudeSamples reports that the plugin is there, whatever it has read.
func hasClaudeSamples(projects string) bool {
	info, err := os.Stat(claudeSampleFolder(filepath.Dir(projects)))
	return err == nil && info.IsDir()
}

// claudeSamples are the readings of the sessions that were in use within the
// life of a reading. An older one may be of another login, since the record of
// a login does not say since when it holds.
func claudeSamples(projects string, login claudeLogin, s Source, now time.Time) []meter.Sample {
	organization := login.organization()
	if organization == "" {
		return nil
	}
	s.Account = s.claudeAccount(organization)
	folder, err := os.OpenRoot(claudeSampleFolder(filepath.Dir(projects)))
	if err != nil {
		return nil
	}
	defer func() { _ = folder.Close() }()
	files, err := fs.Glob(folder.FS(), "*.json")
	if err != nil {
		return nil
	}
	var samples []meter.Sample
	for _, file := range files {
		if capture, ok := readClaudeSample(folder, file, projects, now); ok {
			samples = append(samples, capture.samples(s, now)...)
		}
	}
	return freshClaude(samples, now)
}

// readClaudeSample takes the quota of one session. A status line is drawn
// again without a new answer, so the reading is as old as the last answer that
// it can have heard of.
func readClaudeSample(folder *os.Root, file, projects string, now time.Time) (claudeCapture, bool) {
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
	drawn := time.UnixMilli(sample.At)
	if now.Sub(drawn) > meter.WindowTTL {
		return claudeCapture{}, false // and so is the answer before it
	}
	at := lastClaudeAnswer(projects, sample.Payload.Transcript, drawn)
	if at.IsZero() {
		return claudeCapture{}, false
	}
	limits := sample.Payload.Limits
	return claudeCapture{FiveHour: limits.FiveHour.reading(at), SevenDay: limits.SevenDay.reading(at)}, true
}

func readSmallJSON(folder *os.Root, file string, limit int64, into any) bool {
	f, err := folder.Open(file)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	return decodeSmallJSON(f, limit, into)
}

func decodeSmallJSON(r io.Reader, limit int64, into any) bool {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	return err == nil && int64(len(data)) <= limit && json.Unmarshal(data, into) == nil
}
