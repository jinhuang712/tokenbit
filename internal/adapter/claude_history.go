package adapter

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

const maxClaudeHistoryBytes = 4 << 20

var claudeHistoryOrgID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type claudeHistoryEntry struct {
	At  int64   `json:"t"`
	Org *string `json:"org"`
	Use *struct {
		FiveHour *float64 `json:"fh"`
		Weekly   *float64 `json:"sd"`
	} `json:"u"`
}

type claudeHistoryFile struct {
	Version int                  `json:"version"`
	Samples []claudeHistoryEntry `json:"samples"`
}

// ClaudeHistory reads an entire Claude Desktop plan quota history snapshot.
func ClaudeHistory(r io.Reader) ([]meter.Sample, error) {
	history, err := decodeClaudeHistory(r)
	if err != nil {
		return nil, err
	}
	var samples []meter.Sample
	for _, entry := range history.Samples {
		more, err := entry.samples()
		if err != nil {
			return nil, err
		}
		samples = append(samples, more...)
	}
	return samples, nil
}

func decodeClaudeHistory(r io.Reader) (claudeHistoryFile, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxClaudeHistoryBytes+1))
	if err != nil {
		return claudeHistoryFile{}, errors.New("could not read Claude Desktop quota history")
	}
	if len(data) > maxClaudeHistoryBytes {
		return claudeHistoryFile{}, errors.New("Claude Desktop quota history exceeds size limit")
	}
	var history claudeHistoryFile
	if err := json.Unmarshal(data, &history); err != nil {
		return claudeHistoryFile{}, errors.New("malformed Claude Desktop quota history")
	}
	if history.Version != 2 || history.Samples == nil {
		return claudeHistoryFile{}, errors.New("unsupported Claude Desktop quota history schema")
	}
	return history, nil
}

func (entry claudeHistoryEntry) samples() ([]meter.Sample, error) {
	if entry.Use == nil {
		return nil, errors.New("missing Claude Desktop quota history usage")
	}
	if entry.Org == nil || (entry.Use.FiveHour == nil && entry.Use.Weekly == nil) {
		return nil, nil
	}
	if !claudeHistoryOrgID.MatchString(*entry.Org) {
		return nil, errors.New("invalid Claude Desktop quota history organization")
	}
	at := time.UnixMilli(entry.At).UTC()
	if entry.At <= 0 || at.Year() > 9999 {
		return nil, errors.New("invalid Claude Desktop quota history timestamp")
	}
	account := "org-" + meter.Hash(strings.ToLower(*entry.Org))
	return buildHistoryWindows(account, at, entry.Use.FiveHour, entry.Use.Weekly)
}

func buildHistoryWindows(account string, at time.Time, fiveHour, weekly *float64) ([]meter.Sample, error) {
	var samples []meter.Sample
	for _, window := range [...]struct {
		period  string
		minutes int64
		used    *float64
	}{
		{"5h", 300, fiveHour},
		{"weekly", 10080, weekly},
	} {
		if window.used == nil {
			continue
		}
		sample := meter.Sample{
			Client: "claude-desktop", Subscription: "claude", Account: account,
			Pool: "claude", Origin: "claude_history", AsOf: at,
			Period: window.period, Minutes: window.minutes, Used: window.used,
		}
		if !sample.Valid() {
			return nil, errors.New("invalid Claude Desktop quota history percentage")
		}
		samples = append(samples, sample)
	}
	return samples, nil
}
