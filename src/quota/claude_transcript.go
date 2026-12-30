package quota

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	claudeTailChunk = 256 << 10 // holds the last answer nearly always
	claudeTailLimit = 16 << 20
	claudeFlushSkew = 2 * time.Second // of an answer behind its status line
)

func isClaudeTranscript(projectsRoot, transcript string) bool {
	projects, _, err := findClaudeTranscript(projectsRoot, transcript)
	if err != nil {
		return false
	}
	_ = projects.Close()
	return true
}

// findClaudeTranscript gives the opened projects and the place of a transcript
// in them, through symbolic links on either side. Nothing outside is found.
func findClaudeTranscript(projectsRoot, transcript string) (*os.Root, string, error) {
	for _, path := range [...]string{projectsRoot, transcript} {
		if isNetworkPath(path) || !filepath.IsAbs(path) {
			return nil, "", errClaudeScope
		}
	}
	root, rootErr := filepath.EvalSymlinks(projectsRoot)
	target, targetErr := filepath.EvalSymlinks(transcript)
	if err := errors.Join(rootErr, targetErr); err != nil {
		return nil, "", err
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return nil, "", errClaudeScope
	}
	projects, err := os.OpenRoot(root)
	if err != nil {
		return nil, "", err
	}
	if !holdsRegularFile(projects, rel, target) {
		_ = projects.Close()
		return nil, "", errClaudeScope
	}
	return projects, rel, nil
}

// isNetworkPath reports a path that names another computer. Windows connects to
// it, with the login of the user, as soon as anything looks the path up. It
// takes both slashes for the same.
func isNetworkPath(path string) bool {
	slash := func(c byte) bool { return c == '/' || c == '\\' }
	return len(path) > 1 && slash(path[0]) && slash(path[1])
}

// holdsRegularFile confirms identity as well as path containment, including on
// Windows volumes that permit differently cased directory names.
func holdsRegularFile(root *os.Root, rel, target string) bool {
	inside, err := root.Stat(rel)
	if err != nil || !inside.Mode().IsRegular() {
		return false
	}
	outside, err := os.Stat(target)
	return err == nil && os.SameFile(inside, outside)
}

// lastClaudeAnswer is when a transcript in projects last got an answer that a
// status line can have heard of when it was drawn, zero when its end has none.
func lastClaudeAnswer(projects, transcript string, drawn time.Time) time.Time {
	root, rel, err := findClaudeTranscript(projects, transcript)
	if err != nil {
		return time.Time{}
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(rel)
	if err != nil {
		return time.Time{}
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return time.Time{}
	}
	at := claudeAnswerBefore(f, info.Size(), drawn.Add(claudeFlushSkew))
	if at.After(drawn) {
		return drawn
	}
	return at
}

// claudeAnswerBefore reads a transcript from its end. The output of a tool may
// stand between, so each step back is twice as long as the one before.
func claudeAnswerBefore(r io.ReaderAt, size int64, until time.Time) time.Time {
	floor := max(0, size-claudeTailLimit)
	var rest []byte // of a line that began before the last step
	for end, step := size, int64(claudeTailChunk); end > floor; step *= 2 {
		start := max(floor, end-step)
		part := make([]byte, end-start, end-start+int64(len(rest)))
		if n, _ := r.ReadAt(part, start); n < len(part) {
			return time.Time{} // it shrank since, or cannot be read
		}
		lines := bytes.Split(append(part, rest...), []byte("\n"))
		if start > 0 {
			rest, lines = lines[0], lines[1:]
		}
		for _, line := range slices.Backward(lines) {
			if at := claudeAnswerTime(line); !at.IsZero() && !at.After(until) {
				return at
			}
		}
		end = start
	}
	return time.Time{}
}

// claudeAnswerTime is zero for a line that is no answer. What Claude Code says
// in place of one, after a request that failed, tells nothing of the quota.
func claudeAnswerTime(line []byte) time.Time {
	if !bytes.Contains(line, []byte(`"assistant"`)) {
		return time.Time{} // without parsing the long output of a tool
	}
	var entry struct {
		Type    string          `json:"type"`
		At      time.Time       `json:"timestamp"`
		Failed  json.RawMessage `json:"isApiErrorMessage"`
		Message struct {
			Model string `json:"model"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &entry) != nil || entry.Type != "assistant" {
		return time.Time{}
	}
	if string(entry.Failed) == "true" || entry.Message.Model == "<synthetic>" {
		return time.Time{}
	}
	return entry.At
}
