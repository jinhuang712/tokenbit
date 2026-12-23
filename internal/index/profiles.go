package index

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/gofrs/flock"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

const ProfilesFile = "profiles.json"

type profileRoot struct {
	Root
	id, name string
	extra    bool
}

type profileEntry struct {
	Client string `json:"client"`
	Path   string `json:"path"`
	Name   string `json:"name"`
}

const (
	maxProfilesSize  = 1 << 20
	profileNonceSize = 8
	profileFilePerm  = 0600
)

var (
	errProfiles        = errors.New("invalid_profiles")
	errProfilePath     = errors.New("invalid_profile_path")
	errProfileWrite    = errors.New("profile_write_failed")
	errProfileConflict = errors.New("profile_edit_conflict")
)

func profileID(client, path string) string {
	return meter.Hash("profile\x00" + client + "\x00" + pathKey(path))
}

func pathKey(path string) string {
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

// Resolve the existing directory tree even if the client has yet to create its root.
func canonicalRoot(path string) (string, error) {
	path = filepath.Clean(path)
	for ancestor := path; ; ancestor = filepath.Dir(ancestor) {
		if _, err := os.Lstat(ancestor); err == nil {
			resolved, err := filepath.EvalSymlinks(ancestor)
			if err != nil {
				return "", errProfiles
			}
			if st, err := os.Stat(resolved); err != nil || !st.IsDir() {
				return "", errProfiles
			}
			rel, err := filepath.Rel(ancestor, path)
			if err != nil {
				return "", errProfiles
			}
			return filepath.Join(resolved, rel), nil
		} else if !errors.Is(err, os.ErrNotExist) || filepath.Dir(ancestor) == ancestor {
			return "", errProfiles
		}
	}
}

func defaultProfiles(roots []Root) ([]profileRoot, []string) {
	profiles := make([]profileRoot, 0, len(roots))
	paths := make([]string, 0, len(roots))
	seen := make(map[string]bool, len(roots))
	for _, root := range roots {
		// Retain the original path spelling for default stream keys on upgrade.
		path, err := filepath.Abs(root.Path)
		if err != nil {
			path = filepath.Clean(root.Path)
		}
		if canonical, err := canonicalRoot(path); err == nil {
			path = canonical
		}
		id := profileID(root.Client, path)
		if seen[id] {
			continue
		}
		seen[id] = true
		profiles = append(profiles, profileRoot{Root: root, id: id, name: "default"})
		paths = append(paths, path)
	}
	return profiles, paths
}

func loadProfiles(dir string, roots []Root) ([]profileRoot, error) {
	defaults, paths := defaultProfiles(roots)
	entries, _, err := readProfileEntries(filepath.Join(dir, ProfilesFile))
	if err != nil || len(entries) == 0 {
		return defaults, err
	}
	paths, err = includeStorePath(paths, dir)
	if err != nil {
		return defaults, err
	}
	extras, err := resolveProfiles(entries, paths)
	return append(defaults, extras...), err
}

func includeStorePath(paths []string, dir string) ([]string, error) {
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, errProfiles
	}
	path, err = canonicalRoot(path)
	if err != nil {
		return nil, err
	}
	return append(paths, path), nil
}

func readProfileEntries(path string) ([]profileEntry, []byte, error) {
	f, info, err := openRegularNoBlock(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil || info.Size() > maxProfilesSize {
		if f != nil {
			_ = f.Close()
		}
		return nil, nil, errProfiles
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxProfilesSize+1))
	if err != nil || len(data) > maxProfilesSize {
		return nil, nil, errProfiles
	}
	return decodeProfileEntries(data)
}

func decodeProfileEntries(data []byte) ([]profileEntry, []byte, error) {
	var entries []profileEntry
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&entries) != nil || d.Decode(new(any)) != io.EOF || entries == nil {
		return nil, nil, errProfiles
	}
	return entries, data, nil
}

func resolveProfiles(entries []profileEntry, occupied []string) ([]profileRoot, error) {
	var profiles []profileRoot
	names := map[string]bool{}
	for _, entry := range entries {
		k := entry.Client + "|" + strings.ToLower(entry.Name)
		if strings.EqualFold(entry.Name, "default") || names[k] {
			return nil, errProfiles
		}
		names[k] = true
		if !meter.Known(entry.Client) || !filepath.IsAbs(entry.Path) || strings.ContainsRune(entry.Path, 0) ||
			meter.Label(entry.Name) == "" || strings.ContainsAny(entry.Name, ":/") {
			return nil, errProfiles
		}
		root, err := canonicalRoot(entry.Path)
		if err != nil {
			return nil, errProfiles
		}
		for _, other := range occupied {
			if rootedAt(root, other) || rootedAt(other, root) {
				return nil, errProfiles
			}
		}
		occupied = append(occupied, root)
		profiles = append(profiles, profileRoot{Root: Root{entry.Client, root}, id: profileID(entry.Client, root), name: entry.Name, extra: true})
	}
	return profiles, nil
}

func rootedAt(path, root string) bool {
	path, root = pathKey(path), pathKey(root)
	return path == root || strings.HasPrefix(path, strings.TrimSuffix(root, "/")+"/")
}

// AddProfile updates the private local profile configuration. Paths are accepted
// only for existing directories, while a manually configured root may arrive later.
func AddProfile(dir string, roots []Root, client, name, path string) error {
	entry, paths, err := prepareNewProfile(dir, roots, client, name, path)
	if err != nil {
		return err
	}
	return appendLockedProfile(dir, entry, paths)
}

func prepareNewProfile(dir string, roots []Root, client, name, path string) (profileEntry, []string, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return profileEntry{}, nil, errProfilePath
	}
	canonical, err := canonicalRoot(path)
	if err != nil {
		return profileEntry{}, nil, errProfilePath
	}
	if st, err := os.Stat(canonical); err != nil || !st.IsDir() {
		return profileEntry{}, nil, errProfilePath
	}
	_, paths := defaultProfiles(roots)
	paths, err = includeStorePath(paths, dir)
	if err != nil {
		return profileEntry{}, nil, err
	}
	entry := profileEntry{Client: client, Name: name, Path: canonical}
	if _, err := resolveProfiles([]profileEntry{entry}, paths); err != nil {
		return profileEntry{}, nil, err
	}
	return entry, paths, nil
}

// ExtraProfile is a folder of logs that was added by hand.
type ExtraProfile = profileEntry

// ExtraProfiles lists the folders that were added by hand.
func ExtraProfiles(dir string) ([]ExtraProfile, error) {
	entries, _, err := readProfileEntries(filepath.Join(dir, ProfilesFile))
	if entries == nil {
		entries = []ExtraProfile{}
	}
	return entries, err
}

// RemoveProfile stops the reading of an added folder. What was read stays.
func RemoveProfile(dir, client, name string) error {
	return editProfiles(dir, func(entries []profileEntry) ([]profileEntry, error) {
		kept := slices.DeleteFunc(slices.Clone(entries), func(e profileEntry) bool { return e.Client == client && e.Name == name })
		if len(kept) == len(entries) {
			return nil, errProfiles
		}
		return kept, nil
	})
}

func appendLockedProfile(dir string, entry profileEntry, paths []string) error {
	return editProfiles(dir, func(entries []profileEntry) ([]profileEntry, error) {
		entries = append(entries, entry)
		_, err := resolveProfiles(entries, paths)
		return entries, err
	})
}

func editProfiles(dir string, edit func([]profileEntry) ([]profileEntry, error)) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errProfileWrite
	}
	lock := flock.New(filepath.Join(dir, "profiles.lock"), flock.SetPermissions(0600))
	defer func() { _ = lock.Close() }()
	locked, err := lock.TryLock()
	if err != nil {
		return errProfileWrite
	}
	if !locked {
		return errProfileConflict
	}
	entries, expected, err := readProfileEntries(filepath.Join(dir, ProfilesFile))
	if err != nil {
		return err
	}
	if entries, err = edit(entries); err != nil {
		return err
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil || len(data)+1 > maxProfilesSize {
		return errProfiles
	}
	return writeProfileEntries(filepath.Join(dir, ProfilesFile), append(data, '\n'), expected)
}

func readProfileRawFromRoot(root *os.Root, name string) ([]byte, error) {
	f, info, err := openRegularInRoot(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errProfiles
	}
	defer func() { _ = f.Close() }()
	if info.Size() > maxProfilesSize {
		return nil, errProfiles
	}
	data, err := io.ReadAll(io.LimitReader(f, maxProfilesSize+1))
	if err != nil || len(data) > maxProfilesSize {
		return nil, errProfiles
	}
	_, raw, err := decodeProfileEntries(data)
	return raw, err
}

func writeProfileEntries(path string, data, expected []byte) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return errProfileWrite
	}
	defer func() { _ = root.Close() }()
	base := filepath.Base(path)
	var nonce [profileNonceSize]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return errProfileWrite
	}
	tmpName := ".profiles-" + hex.EncodeToString(nonce[:]) + ".tmp"
	tmp, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, profileFilePerm)
	if err != nil {
		return errProfileWrite
	}
	defer func() { _ = root.Remove(tmpName) }()
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if errors.Join(err, tmp.Close()) != nil {
		return errProfileWrite
	}
	current, err := readProfileRawFromRoot(root, base)
	if err != nil || !bytes.Equal(current, expected) {
		return errProfileConflict
	}
	if err := root.Rename(tmpName, base); err != nil {
		return errProfileWrite
	}
	return nil
}
