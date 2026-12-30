package meter

import (
	"regexp"
	"strings"
)

// The clients that Tokenbit reads by itself have fixed names. Everything that
// an extension brings is named ext.<adapter>.<local>, so that neither can take
// the place of the other, nor of what another adapter brings.

const extNamespace = "ext."

var extSegment = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,31}$")

// BuiltInClient reports a client that Tokenbit reads by itself.
func BuiltInClient(client string) bool {
	switch client {
	case "codex", "claude", "claude-desktop", "opencode", "gemini", "antigravity", "antigravity-cli":
		return true
	}
	return false
}

// ValidExtSegment reports the name of an adapter, or of one thing it brings.
func ValidExtSegment(s string) bool { return extSegment.MatchString(s) }

// ParseExtID splits the ID of a client, a provider or a subscription that an
// adapter brings.
func ParseExtID(id string) (adapterID, localID string, ok bool) {
	rest, found := strings.CutPrefix(id, extNamespace)
	if !found {
		return "", "", false
	}
	adapterID, localID, _ = strings.Cut(rest, ".")
	if !ValidExtSegment(adapterID) || !ValidExtSegment(localID) {
		return "", "", false
	}
	return adapterID, localID, true
}

// ValidExtClient reports a client that an adapter brings. The adapter need not
// be installed: what it once counted stays on record.
func ValidExtClient(client string) bool {
	_, _, ok := ParseExtID(client)
	return ok
}

// ValidClient reports a name that a client can have.
func ValidClient(client string) bool { return BuiltInClient(client) || ValidExtClient(client) }

// Known reports a client whose usage, rules and folders can be kept.
func Known(client string) bool { return ValidClient(client) }

// ValidSubscription reports a name that a subscription can have in the settings.
// The owner may choose any label, and one that is there already has to stay
// readable, even if it only looks like the name of an extension. What an adapter
// brings has to be named in full, and never holds a colon: see ownedBy and ownID.
func ValidSubscription(id string) bool { return Label(id) != "" }

// ownedBy reports an ID that this adapter may speak of: a name of its own, or
// one outside of the names of extensions.
func ownedBy(adapter, id string) bool {
	return !strings.HasPrefix(id, extNamespace) || ownID(adapter, id)
}

// ownID reports an ID that is named after its adapter.
func ownID(adapter, id string) bool {
	owner, _, ok := ParseExtID(id)
	return ok && owner == adapter
}
