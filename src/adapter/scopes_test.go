package adapter

import (
	"path/filepath"
	"testing"
)

func TestReadScopesOnEverySystem(t *testing.T) {
	home := filepath.Join(t.TempDir(), "me")
	app := filepath.Join(home, "elsewhere")
	env := func(name string) string { return map[string]string{"APPDATA": app, "XDG_DATA_HOME": "relative"}[name] }
	for system, want := range map[string]map[string]string{
		"darwin": {
			"home": home, "config": filepath.Join(home, "Library", "Application Support"), "cache": filepath.Join(home, "Library", "Caches"),
			"vscode_storage": filepath.Join(home, "Library", "Application Support", "Code", "User", "globalStorage"),
		},
		"windows": {"config": app, "data": filepath.Join(home, "AppData", "Local"), "vscode_storage": filepath.Join(app, "Code", "User", "globalStorage")},
		"linux":   {"config": filepath.Join(home, ".config"), "data": filepath.Join(home, ".local", "share")},
	} {
		roots := scopeRoots(system, home, env)
		for root, path := range want {
			if roots[root] != path {
				t.Errorf("%s on %s is %s", root, system, roots[root])
			}
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	got, err := acmeManifest().ResolveReadScopes()
	if err != nil || len(got) != 2 || got[0].Path != filepath.Join(home, ".acme") {
		t.Fatal(got, err)
	}
}
