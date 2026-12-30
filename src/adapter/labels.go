package adapter

import (
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// The index and the interface show the names of connections, models, versions
// and pools as an adapter writes them. That is why no path may pass for one: a
// path names the person whose computer it is on.

const (
	maxModelSlashes = 2   // vendor/org/model
	maxModelName    = 128 // as in the index
)

var (
	plainName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,127}$")
	modelPart = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._:+-]{0,127}$")
	// drive is how a path of Windows begins. It is also refused without a slash.
	drive = regexp.MustCompile("^[a-zA-Z]:")
)

// pathParts are folders that every system has near its root or in the folder
// of a person, in small letters. No vendor of models goes by such a name.
var pathParts = []string{
	"users", "home", "root", "private", "tmp", "var", "etc", "opt", "usr", "mnt", "volumes", "library", "applications",
	"windows", "programdata", "appdata", "documents", "desktop", "downloads",
}

// cleanName keeps a name without a slash and without a colon, and gives nothing
// for any other text.
func cleanName(s string) string {
	if !plainName.MatchString(s) || strings.Contains(s, "..") {
		return ""
	}
	return s
}

// cleanModel keeps the name of a model, which can name its vendor first. Only
// its last part can have a colon, as in vendor/model:free.
func cleanModel(s string) string {
	parts := strings.Split(s, "/")
	last := len(parts) - 1
	if len(s) > maxModelName || last > maxModelSlashes || strings.Contains(s, "..") {
		return ""
	}
	if !modelPart.MatchString(parts[last]) || slices.ContainsFunc(parts[:last], func(part string) bool { return !plainName.MatchString(part) }) {
		return ""
	}
	if slices.ContainsFunc(parts, drive.MatchString) || last > 0 && slices.ContainsFunc(parts, isPathPart) {
		return ""
	}
	return s
}

func isPathPart(part string) bool { return slices.Contains(pathParts, strings.ToLower(part)) }

// cleanText keeps a short text for people, which no address and no path is.
func cleanText(s string) string {
	if !meter.ValidName(s) || drive.MatchString(s) {
		return ""
	}
	return s
}

// isName reports a name that cleaning leaves as it is, and maybeName one that
// need not be there.
func isName(s string) bool    { return s != "" && cleanName(s) == s }
func maybeName(s string) bool { return cleanName(s) == s }
