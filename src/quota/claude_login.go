package quota

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// Claude Code writes down who is logged in, and beside it the quota that it
// last showed for /usage. Reading both at once tells whose quota it is.

// A long history of projects makes this record large.
const claudeLoginLimit = 16 << 20

type claudeLogin struct {
	Account struct {
		ID           string `json:"accountUuid"`
		Organization string `json:"organizationUuid"`
	} `json:"oauthAccount"`
	// Usage stays raw, so that a new form of it does not hide the login.
	Usage *json.RawMessage `json:"cachedUsageUtilization"`
}

// readClaudeLogin is the record of the login that a folder of Claude Code
// uses, empty without a login.
func readClaudeLogin(home string) claudeLogin {
	inside, beside := filepath.Join(home, ".claude.json"), filepath.Clean(home)+".json"
	places := [...]string{inside, beside}
	if filepath.Base(home) == ".claude" {
		// The usual folder has its record beside it. One inside is left over.
		places = [...]string{beside, inside}
	}
	for _, file := range places {
		// The first one that is there counts, even if it names no login or
		// cannot be read: the other one may be of an earlier login.
		if _, err := os.Lstat(file); !errors.Is(err, os.ErrNotExist) {
			return readClaudeLoginFile(file)
		}
	}
	return claudeLogin{}
}

// readClaudeLoginFile follows a symbolic link, since many keep their settings
// elsewhere. Only a regular file is opened, as a pipe would never end.
func readClaudeLoginFile(file string) claudeLogin {
	resolved, err := filepath.EvalSymlinks(file)
	if err != nil {
		return claudeLogin{}
	}
	if info, err := os.Stat(resolved); err != nil || !info.Mode().IsRegular() {
		return claudeLogin{}
	}
	root, err := os.OpenRoot(filepath.Dir(resolved))
	if err != nil {
		return claudeLogin{}
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.Base(resolved))
	if err != nil {
		return claudeLogin{}
	}
	defer func() { _ = f.Close() }()
	var login claudeLogin
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !decodeSmallJSON(f, claudeLoginLimit, &login) || login.Account.Organization == "" {
		return claudeLogin{}
	}
	return login
}

// organization names it as the history of Claude Desktop does, so that both
// are one account.
func (l claudeLogin) organization() string { return hashClaudeOrg(l.Account.Organization) }

func hashClaudeOrg(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	return "org-" + meter.Hash(strings.ToLower(id))
}

// claudeAccount is where the readings of a login go. The usage that belongs to
// them is under the name that the owner gave the account, if there is one.
func (s Source) claudeAccount(organization string) string {
	if s.Unnamed() || strings.HasPrefix(s.Account, "org-") {
		return organization
	}
	return s.Account
}

func claudeOrganization(home string) string { return readClaudeLogin(home).organization() }

// samples are the fresh windows that Claude Code keeps for /usage. They count
// only for the account that is logged in now.
func (l claudeLogin) samples(s Source, now time.Time) []meter.Sample {
	if l.Usage == nil {
		return nil
	}
	var cache struct {
		Fetched int64  `json:"fetchedAtMs"`
		Account string `json:"accountUuid"`
		Windows struct {
			FiveHour json.RawMessage `json:"five_hour"`
			SevenDay json.RawMessage `json:"seven_day"`
		} `json:"utilization"`
	}
	if json.Unmarshal(*l.Usage, &cache) != nil {
		return nil
	}
	organization := l.organization()
	if organization == "" || l.Account.ID == "" || !strings.EqualFold(cache.Account, l.Account.ID) {
		return nil
	}
	s.Account = s.claudeAccount(organization)
	at := time.UnixMilli(cache.Fetched)
	if cache.Fetched <= 0 || at.After(now) {
		return nil
	}
	var samples []meter.Sample
	for _, window := range [...]struct {
		data    json.RawMessage
		period  string
		minutes int64
	}{
		{cache.Windows.FiveHour, "5h", 300},
		{cache.Windows.SevenDay, "weekly", 10080},
	} {
		used, reset, ok := parseClaudeCacheWindow(window.data)
		if !ok {
			continue
		}
		sample := s.Sample("claude", at, reset, window.minutes, used)
		sample.Period = window.period
		sample.Origin = "claude_usage_cache"
		sample.Fixed = false
		samples = append(samples, sample)
	}
	return freshClaude(samples, now) // which also drops what is out of range
}

// parseClaudeCacheWindow gives a zero reset for a window that names none.
func parseClaudeCacheWindow(data json.RawMessage) (used float64, reset time.Time, ok bool) {
	var window struct {
		Used    *float64 `json:"utilization"`
		Precise *float64 `json:"utilization_precise"`
		Reset   string   `json:"resets_at"`
	}
	if json.Unmarshal(data, &window) != nil {
		return 0, time.Time{}, false
	}
	percent := window.Precise
	if percent == nil {
		percent = window.Used
	}
	if percent == nil {
		return 0, time.Time{}, false
	}
	if window.Reset != "" {
		var err error
		if reset, err = time.Parse(time.RFC3339, window.Reset); err != nil {
			return 0, time.Time{}, false
		}
	}
	return *percent, reset, true
}
