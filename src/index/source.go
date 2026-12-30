package index

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

type Root struct{ Client, Path string }

func Roots(home string) []Root {
	path := func(env string, part ...string) string {
		if v := os.Getenv(env); v != "" && filepath.IsAbs(v) {
			return filepath.Clean(v)
		}
		return filepath.Join(home, filepath.Join(part...))
	}
	data := path("XDG_DATA_HOME", ".local", "share")
	roots := []Root{
		{"codex", path("CODEX_HOME", ".codex")},
		{"claude", filepath.Join(path("CLAUDE_CONFIG_DIR", ".claude"), "projects")},
		{"opencode", filepath.Join(data, "opencode")},
		{"antigravity", filepath.Join(home, ".gemini", "antigravity", "conversations")},
		{"antigravity-cli", filepath.Join(home, ".gemini", "antigravity-cli", "conversations")},
		{"gemini", filepath.Join(home, ".gemini", "tmp")},
	}
	if appData := desktopAppData(home, path); appData != "" {
		roots = append(roots, Root{"claude-desktop", filepath.Join(appData, "Claude")})
	}
	return roots
}

func desktopAppData(home string, envPath func(string, ...string) string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support")
	case "windows":
		return envPath("APPDATA", "AppData", "Roaming")
	default:
		return ""
	}
}

type file struct {
	path, key, client, profile string
	extraProfile, packed, db   bool
	modified                   int64

	subagent  bool                // of Claude Code
	parent    *file               // the transcript that started it, if the layout tells
	inherited adapter.ClaudeRoute // the route that it starts with
}

type Source struct {
	OpenCodeLoginStore string `json:"opencode_login_store,omitempty"`
	WindowStatus       string `json:"window_status,omitempty"`

	Adapter      string         `json:"adapter,omitempty"` // empty for what Tokenbit reads by itself
	Client       string         `json:"client"`
	Profile      string         `json:"profile,omitempty"`
	ProfileName  string         `json:"profile_name,omitempty"`
	ExtraProfile bool           `json:"extra_profile,omitempty"`
	Status       string         `json:"status"`
	Files        int            `json:"files"`
	Failed       int            `json:"failed"`
	Missing      int            `json:"missing"`
	Pending      int            `json:"pending"`
	LastSuccess  time.Time      `json:"last_success,omitzero"`
	Errors       map[string]int `json:"errors,omitempty"`
	Configured   []Connection   `json:"configured,omitempty"`
}

type Status struct {
	Sources       []Source `json:"sources"`
	Used          []Use    `json:"used,omitempty"` // left out of every answer, which has Found
	SettingsError bool     `json:"invalid_preferences,omitempty"`
	ProfilesError bool     `json:"invalid_profiles,omitempty"`
}

func sourceDirs(root Root) []string {
	if root.Client == "codex" {
		return []string{filepath.Join(root.Path, "sessions"), filepath.Join(root.Path, "archived_sessions")}
	}
	return []string{root.Path}
}

func inventory(root profileRoot) ([]file, Source) {
	src := Source{Client: root.Client, Profile: root.id, ProfileName: root.name, ExtraProfile: root.extra, Status: "not_found"}
	if !meter.BuiltInClient(root.Client) {
		return nil, src // only its adapter knows what in there is a log
	}
	var out []file
	for _, dir := range sourceDirs(root.Root) {
		// The desktop profile also contains browser storage. Only inspect the
		// dedicated usage file, without walking any other part of the directory.
		if root.Client == "claude-desktop" {
			dir = filepath.Join(dir, "plan-usage-history.json")
		}
		out = walkSourceDir(root, dir, &src, out)
	}
	src.Files = len(out)
	if src.Files > 0 {
		src.Status = "ready"
	}
	if src.Failed > 0 {
		src.Status = "restricted"
	}
	slices.SortFunc(out, func(a, b file) int { return cmp.Compare(b.modified, a.modified) })
	return out, src
}

type sourceWalker struct {
	root profileRoot
	dir  string
	src  *Source
}

func walkSourceDir(root profileRoot, dir string, src *Source, out []file) []file {
	w := sourceWalker{root: root, dir: dir, src: src}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		f, walkErr, keep := w.inspect(path, d, err)
		if keep {
			out = append(out, f)
		}
		return walkErr
	})
	return out
}

func (w sourceWalker) inspect(path string, d fs.DirEntry, err error) (file, error, bool) {
	if err != nil {
		if path != w.dir || !errors.Is(err, fs.ErrNotExist) {
			w.src.Failed++
		}
		return file{}, nil, false
	}
	if d.IsDir() {
		return file{}, visitSourceDir(w.root.Client, w.dir, path, w.src), false
	}
	if !d.Type().IsRegular() {
		return file{}, nil, false
	}
	match := matchSourceFile(w.root.Client, path, d.Name())
	if !match.ok {
		return file{}, nil, false
	}
	f, ok := buildSourceFile(w.root, path, d, match)
	if !ok {
		w.src.Failed++
		return file{}, nil, false
	}
	return f, nil, true
}

func visitSourceDir(client, rootDir, path string, src *Source) error {
	if client == "claude-desktop" {
		src.Failed++
		return filepath.SkipDir
	}
	if client == "opencode" && path != rootDir {
		return filepath.SkipDir
	}
	if path == rootDir {
		src.Status = "empty"
	}
	return nil
}

type sourceFileMatch struct {
	db bool
	ok bool
}

func matchSourceFile(client, path, name string) sourceFileMatch {
	switch client {
	case "codex":
		return sourceFileMatch{ok: strings.HasSuffix(strings.TrimSuffix(name, ".zst"), ".jsonl")}
	case "claude-desktop":
		return sourceFileMatch{ok: name == "plan-usage-history.json"}
	case "claude":
		return sourceFileMatch{ok: strings.HasSuffix(name, ".jsonl")}
	case "gemini":
		return sourceFileMatch{ok: filepath.Base(filepath.Dir(path)) == "chats" && strings.HasPrefix(name, "session-") && (strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".jsonl"))}
	case "opencode":
		return sourceFileMatch{db: true, ok: name == "opencode.db"}
	case "antigravity", "antigravity-cli":
		return sourceFileMatch{db: true, ok: strings.HasSuffix(name, ".db")}
	default:
		return sourceFileMatch{}
	}
}

func buildSourceFile(root profileRoot, path string, d fs.DirEntry, match sourceFileMatch) (file, bool) {
	info, err := d.Info()
	if err != nil {
		return file{}, false
	}
	mod := info.ModTime().UnixNano()
	if match.db {
		if wal, err := os.Lstat(path + "-wal"); err == nil {
			mod = max(mod, wal.ModTime().UnixNano())
		}
	}
	f := locateSourceFile(root, path)
	f.packed, f.db, f.modified = strings.HasSuffix(d.Name(), ".zst"), match.db, mod
	return f, true
}

func locateSourceFile(root profileRoot, path string) file {
	keyPath := filepath.ToSlash(path)
	if root.extra {
		keyPath = pathKey(path)
	}
	f := file{path: path, key: meter.Hash(root.Client + "|" + keyPath), client: root.Client, profile: root.id, extraProfile: root.extra}
	var above string
	if above, f.subagent = claudeParentPath(root, path); above != "" {
		parent := locateSourceFile(root, above)
		f.parent = &parent
	}
	return f
}

// claudeParentPath reports a log of a subagent, and finds the transcript that
// started it. Claude Code keeps a/subagents beside a.jsonl, with the logs in it
// or, for a workflow, in folders further down.
func claudeParentPath(root profileRoot, path string) (parent string, subagent bool) {
	if root.Client != "claude" {
		return "", false
	}
	for dir := filepath.Dir(path); isBelow(dir, root.Path); dir = filepath.Dir(dir) {
		if filepath.Base(dir) != "subagents" {
			continue
		}
		if session := filepath.Dir(dir); isBelow(session, root.Path) {
			return session + ".jsonl", true
		}
		return "", true
	}
	return "", false
}

func isBelow(path, root string) bool {
	return rootedAt(path, root) && !rootedAt(root, path)
}

func isRegularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}
