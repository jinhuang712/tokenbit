// Command notices writes THIRD_PARTY_LICENSES: the licence of everything that
// the packages contain, on macOS and on Windows. The packages ship the file.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const output = "THIRD_PARTY_LICENSES"

const intro = `Tokenbit is made with the works below. Each stands under its own licence.
Written by "make notices"; do not edit.
`

var licenceFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents)([-._].*)?$`)

// goTwin stands under the licence of Go itself, which not every installation
// of Go keeps beside it.
const goTwin = "golang.org/x/sys"

// notice is one licence text and what it covers.
type notice struct{ name, text string }

// listed is what "go list" tells about a package.
type listed struct {
	Dir      string
	Standard bool
	Module   *struct {
		Path, Version, Dir string
		Main               bool
	}
}

func main() {
	if err := write(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

func write(ctx context.Context) error {
	folders := map[string]string{} // of licences, and what they cover
	for _, system := range []string{"darwin", "windows"} {
		packages, err := dependencies(ctx, system)
		if err != nil {
			return err
		}
		for _, one := range packages {
			one.addTo(folders)
		}
	}
	folders["src/pages/icons"] = "Lobe Icons, https://github.com/lobehub/lobe-icons"
	var notices []notice
	for _, folder := range slices.Sorted(maps.Keys(folders)) {
		found, err := read(folder, folders[folder])
		if err != nil {
			return err
		}
		notices = append(notices, found...)
	}
	slices.SortFunc(notices, func(a, b notice) int { return strings.Compare(a.name, b.name) })
	return os.WriteFile(output, page(notices), 0o600)
}

func dependencies(ctx context.Context, system string) ([]listed, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-json=Dir,Standard,Module", "-tags=mygo_nowebview", "./src")
	cmd.Env = append(os.Environ(), "GOOS="+system, "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var out []listed
	for in := json.NewDecoder(bytes.NewReader(data)); ; {
		var one listed
		err := in.Decode(&one)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
}

// addTo adds the folders from the package up to its module: a part of a
// module may stand under a licence of its own.
func (l listed) addTo(folders map[string]string) {
	if l.Standard || l.Module == nil || l.Module.Main {
		return
	}
	for dir := l.Dir; strings.HasPrefix(dir, l.Module.Dir); dir = filepath.Dir(dir) {
		part := strings.TrimPrefix(dir, l.Module.Dir)
		name := l.Module.Path + filepath.ToSlash(part) + " " + l.Module.Version
		if l.Module.Path == goTwin && part == "" {
			name = "Go, and " + name
		}
		folders[dir] = name
	}
}

func read(folder, name string) ([]notice, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	var out []notice
	entries, err := os.ReadDir(folder)
	for _, entry := range entries {
		if entry.IsDir() || !licenceFile.MatchString(entry.Name()) {
			continue
		}
		text, readErr := root.ReadFile(entry.Name())
		err = errors.Join(err, readErr)
		out = append(out, notice{name + ", " + entry.Name(), strings.TrimSpace(strings.ReplaceAll(string(text), "\r\n", "\n"))})
	}
	return out, errors.Join(err, root.Close())
}

func page(notices []notice) []byte {
	line := strings.Repeat("-", 78)
	var out strings.Builder
	out.WriteString(intro)
	for _, n := range notices {
		out.WriteString("\n" + line + "\n" + n.name + "\n" + line + "\n\n" + n.text + "\n")
	}
	return []byte(out.String())
}
