package adapter

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// The folders that a read scope can begin at.
const (
	rootHome    = "home"
	rootConfig  = "config"
	rootData    = "data"
	rootCache   = "cache"
	rootVSCode  = "vscode_storage"
	windowsOS   = "windows"
	darwinOS    = "darwin"
	appSupport  = "Application Support"
	codeStorage = "globalStorage"
)

// ResolvedScope is a read scope with its path on this computer.
type ResolvedScope struct {
	ReadScope
	Path string `json:"path"`
}

func (s ReadScope) valid() bool {
	switch s.Root {
	case rootHome, rootConfig, rootData, rootCache, rootVSCode:
		return cleanRelative(s.Relative)
	}
	return false
}

// ResolveReadScopes finds the paths of the read scopes on this computer.
func (m Manifest) ResolveReadScopes() ([]ResolvedScope, error) {
	if len(m.ReadScopes) == 0 {
		return []ResolvedScope{}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	roots := scopeRoots(runtime.GOOS, home, os.Getenv)
	out := make([]ResolvedScope, 0, len(m.ReadScopes))
	for _, s := range m.ReadScopes {
		root := roots[s.Root]
		if root == "" || !s.valid() {
			return nil, errors.New("invalid_read_scope")
		}
		out = append(out, ResolvedScope{ReadScope: s, Path: filepath.Join(root, filepath.FromSlash(s.Relative))})
	}
	return out, nil
}

// scopeRoots maps the roots for a system. Windows keeps settings that follow
// the user apart from data that stays on the computer, and macOS does not.
func scopeRoots(system, home string, env func(string) string) map[string]string {
	dir := func(name string, part ...string) string {
		if v := env(name); v != "" && filepath.IsAbs(v) {
			return filepath.Clean(v)
		}
		return filepath.Join(home, filepath.Join(part...))
	}
	roots := map[string]string{rootHome: home}
	switch system {
	case darwinOS:
		support := filepath.Join(home, "Library", appSupport)
		roots[rootConfig], roots[rootData], roots[rootCache] = support, support, filepath.Join(home, "Library", "Caches")
	case windowsOS:
		local := dir("LOCALAPPDATA", "AppData", "Local")
		roots[rootConfig], roots[rootData], roots[rootCache] = dir("APPDATA", "AppData", "Roaming"), local, local
	default:
		roots[rootConfig], roots[rootData] = dir("XDG_CONFIG_HOME", ".config"), dir("XDG_DATA_HOME", ".local", "share")
		roots[rootCache] = dir("XDG_CACHE_HOME", ".cache")
	}
	roots[rootVSCode] = filepath.Join(roots[rootConfig], "Code", "User", codeStorage)
	return roots
}
