package index

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/tidwall/jsonc"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

const maxConfigBytes = 2 << 20

type Connection struct {
	Connection string `json:"connection"`
	Model      string `json:"model,omitempty"`
}

// Only project documented labels from user-level settings. A configured
// route says nothing about which requests have been charged to it.
func configured(root profileRoot) ([]Connection, bool) {
	paths, bad := configPaths(root)
	if len(paths) == 0 {
		return nil, bad
	}
	found := map[Connection]bool{}
	add := func(c, m string) {
		addConnection(found, c, m)
	}
	for _, path := range paths {
		data, err := readConfigFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !parseClientConfig(root.Client, data, add) {
			bad = true
		}
	}
	return sortedConnections(found), bad
}

func configPaths(root profileRoot) ([]string, bool) {
	switch root.Client {
	case "codex":
		return []string{filepath.Join(root.Path, "config.toml")}, false
	case "claude", "gemini":
		return []string{filepath.Join(filepath.Dir(root.Path), "settings.json")}, false
	case "opencode":
		return openCodeConfigPaths(root)
	default:
		return nil, false
	}
}

func openCodeConfigPaths(root profileRoot) ([]string, bool) {
	if root.extra {
		return nil, false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, true
	}
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(cfg) {
		cfg = filepath.Join(home, ".config")
	}
	return []string{
		filepath.Join(cfg, "opencode", "opencode.json"),
		filepath.Join(cfg, "opencode", "opencode.jsonc"),
	}, false
}

func addConnection(found map[Connection]bool, conn, model string) {
	if conn == "" {
		conn = "default"
	}
	if meter.Label(conn) == "" || meter.Label(model) != model {
		return
	}
	found[Connection{conn, model}] = true
}

func readConfigFile(path string) ([]byte, error) {
	f, info, err := openRegularNoBlock(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if info.Size() > maxConfigBytes {
		return nil, errors.New("invalid_config_file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil || len(data) > maxConfigBytes {
		return nil, errors.New("config_read_failed")
	}
	return data, nil
}

func parseClientConfig(client string, data []byte, add func(string, string)) bool {
	switch client {
	case "codex":
		return parseCodexConfig(data, add)
	case "opencode", "claude":
		return parseJSONClientConfig(data, add)
	case "gemini":
		return parseGeminiConfig(data, add)
	default:
		return true
	}
}

func parseCodexConfig(data []byte, add func(string, string)) bool {
	var cfg struct {
		Model     string              `toml:"model"`
		Provider  string              `toml:"model_provider"`
		Providers map[string]struct{} `toml:"model_providers"`
		Profiles  map[string]struct {
			Model    string `toml:"model"`
			Provider string `toml:"model_provider"`
		} `toml:"profiles"`
	}
	if toml.Unmarshal(data, &cfg) != nil {
		return false
	}
	if cfg.Provider == "" {
		cfg.Provider = "openai"
	}
	add(cfg.Provider, cfg.Model)
	for c := range cfg.Providers {
		add(c, "")
	}
	for _, v := range cfg.Profiles {
		if v.Model != "" || v.Provider != "" {
			add(v.Provider, v.Model)
		}
	}
	return true
}

func parseJSONClientConfig(data []byte, add func(string, string)) bool {
	var cfg struct {
		Model    string `json:"model"`
		Provider map[string]struct {
			Models map[string]json.RawMessage `json:"models"`
		} `json:"provider"`
	}
	if json.Unmarshal(jsonc.ToJSON(data), &cfg) != nil {
		return false
	}
	if cfg.Model != "" {
		c, m, ok := strings.Cut(cfg.Model, "/")
		if !ok {
			c, m = "", cfg.Model
		}
		add(c, m)
	}
	for c, v := range cfg.Provider {
		add(c, "")
		for m := range v.Models {
			add(c, m)
		}
	}
	return true
}

func parseGeminiConfig(data []byte, add func(string, string)) bool {
	var cfg struct {
		Model struct {
			Name string `json:"name"`
		} `json:"model"`
	}
	if json.Unmarshal(jsonc.ToJSON(data), &cfg) != nil {
		return false
	}
	if cfg.Model.Name != "" {
		add("", cfg.Model.Name)
	}
	return true
}

func sortedConnections(found map[Connection]bool) []Connection {
	list := make([]Connection, 0, len(found))
	for v := range found {
		list = append(list, v)
	}
	slices.SortFunc(list, func(a, b Connection) int {
		return cmp.Or(cmp.Compare(a.Connection, b.Connection), cmp.Compare(a.Model, b.Model))
	})
	return list
}
