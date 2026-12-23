package quota

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

const goAuthLimit = 1 << 20

func readGoLogin(profilePath string) string {
	if profilePath == "" {
		return ""
	}
	path := filepath.Join(profilePath, "auth.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > goAuthLimit {
		return ""
	}
	f, err := openGoAuth(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) || opened.Size() > goAuthLimit {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, goAuthLimit+1))
	if err != nil || len(data) > goAuthLimit {
		return ""
	}
	var providers, login map[string]json.RawMessage
	if json.Unmarshal(data, &providers) != nil || json.Unmarshal(providers["opencode-go"], &login) != nil {
		return ""
	}
	var kind, key string
	if json.Unmarshal(login["type"], &kind) != nil || kind != "api" || json.Unmarshal(login["key"], &key) != nil || !goBearer.MatchString(key) {
		return ""
	}
	return key
}
