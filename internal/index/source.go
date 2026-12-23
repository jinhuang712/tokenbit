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

	"github.com/jinhuang712/tokenbit/internal/meter"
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
}

type Source struct {
	OpenCodeLoginStore string `json:"opencode_login_store,omitempty"`
	WindowStatus       string `json:"window_status,omitempty"`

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
		return sourceFileMatch{ok: true}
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
	keyPath := filepath.ToSlash(path)
	if root.extra {
		keyPath = pathKey(path)
	}
	return file{
		path: path, key: meter.Hash(root.Client + "|" + keyPath), client: root.Client, profile: root.id,
		extraProfile: root.extra, packed: strings.HasSuffix(d.Name(), ".zst"), db: match.db, modified: mod,
	}, true
}
