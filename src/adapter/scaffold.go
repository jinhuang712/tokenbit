package adapter

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// The starter is a whole adapter in Go, with the standard library alone, that
// can be built and checked as it is.

//go:embed scaffold/*.tmpl
var starter embed.FS

// ErrScaffold reports a folder that a starter cannot go into.
var ErrScaffold = errors.New("scaffold_failed")

const (
	sharedDir  = 0o755
	sharedFile = 0o644
)

var starterFiles = []string{"go.mod", "main.go", ManifestFile, "README.md"}

// Scaffold writes the starter of an adapter into a folder, and names the files.
// It never overwrites one.
func Scaffold(dir, id string) ([]string, error) {
	if !meter.ValidExtSegment(id) {
		return nil, bad("id takes up to 32 of a-z, 0-9, _ and -")
	}
	if err := os.MkdirAll(dir, sharedDir); err != nil {
		return nil, fmt.Errorf("%w: the folder cannot be made", ErrScaffold)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: the folder cannot be read", ErrScaffold)
	}
	defer func() { _ = root.Close() }()
	for _, name := range starterFiles {
		if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s is already there", ErrScaffold, name)
		}
	}
	env := "ADAPTER_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_API_KEY"
	fill := strings.NewReplacer("__ID__", id, "__ENV__", env)
	for _, name := range starterFiles {
		text, err := starter.ReadFile("scaffold/" + name + ".tmpl")
		if err == nil {
			err = createFile(root, name, fill.Replace(string(text)))
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %s cannot be written", ErrScaffold, name)
		}
	}
	return append([]string{}, starterFiles...), nil
}

func createFile(root *os.Root, name, text string) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, sharedFile)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}
