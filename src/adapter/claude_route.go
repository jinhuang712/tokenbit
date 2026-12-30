package adapter

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// ClaudeRoute is the way of a request from Claude Code to its model, in names
// that Tokenbit chose. The words of a log are never kept, since they can be an
// address or a key.
type ClaudeRoute struct {
	Provider   string `json:",omitempty"`
	Connection string `json:",omitempty"`
}

var (
	// ClaudeLogin is the login of a subscription. A log that names no route,
	// as all did once, stands for it as well.
	ClaudeLogin = ClaudeRoute{"anthropic", "default"}
	// ClaudeOther is a route that was named, or has to be assumed, but is not known.
	ClaudeOther = ClaudeRoute{meter.Unknown, "other"}
	// ClaudeMultiple stands for the routes of a transcript that changed them.
	ClaudeMultiple = ClaudeRoute{meter.Unknown, "multiple"}

	claudeConflicting = ClaudeRoute{meter.Unknown, "conflicting"}
	claudeCustom      = ClaudeRoute{meter.Unknown, "custom-endpoint"}
	claudeBedrock     = ClaudeRoute{"amazon-bedrock", "amazon-bedrock"}
	claudeVertex      = ClaudeRoute{"google-vertex", "google-vertex"}
	claudeFoundry     = ClaudeRoute{"azure-foundry", "azure-foundry"}
)

var claudeProviders = map[string]ClaudeRoute{
	"custom": claudeCustom, "customendpoint": claudeCustom, "custom-endpoint": claudeCustom, "custom_endpoint": claudeCustom,
	"bedrock": claudeBedrock, "amazon-bedrock": claudeBedrock, "aws-bedrock": claudeBedrock,
	"vertex": claudeVertex, "google-vertex": claudeVertex, "vertex-ai": claudeVertex,
	"foundry": claudeFoundry, "azure-foundry": claudeFoundry, "azure": claudeFoundry,
}

// anthropicConnection tells the ways apart in which Claude Code proves itself
// to Anthropic.
func anthropicConnection(credential string) string {
	switch strings.ToLower(strings.TrimSpace(credential)) {
	case "", "login", "none", "unrecorded":
		return ClaudeLogin.Connection
	case "key", "apikey", "api_key", "api-key":
		return "anthropic-api"
	default:
		return "anthropic-other"
	}
}

func mapClaudeRoute(provider, credential string) ClaudeRoute {
	provider = strings.ToLower(strings.TrimSpace(provider))
	connection := anthropicConnection(credential)
	switch provider {
	case "anthropic":
		return ClaudeRoute{provider, connection}
	case "", "unrecorded":
		if connection == ClaudeLogin.Connection {
			return ClaudeLogin
		}
	}
	return cmp.Or(claudeProviders[provider], ClaudeOther)
}

const claudeRouteRow = "api-request-route"

// claudeRouteWord takes a value that is no text for a word that nobody knows.
type claudeRouteWord string

func (w *claudeRouteWord) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, (*string)(w)) != nil {
		*w = "unreadable"
	}
	return nil
}

func readClaudeRoute(row []byte) (ClaudeRoute, bool) {
	if !bytes.Contains(row, []byte(claudeRouteRow)) {
		return ClaudeRoute{}, false
	}
	var r struct {
		Type       string          `json:"type"`
		Provider   claudeRouteWord `json:"provider"`
		Credential claudeRouteWord `json:"credential"`
	}
	if json.Unmarshal(row, &r) != nil || r.Type != claudeRouteRow {
		return ClaudeRoute{}, false
	}
	return mapClaudeRoute(string(r.Provider), string(r.Credential)), true
}

// ClaudeRouteSummary tells whether a transcript names no route, one or several.
// An answer from before the first name counts for the route that it took.
type ClaudeRouteSummary struct {
	Route    ClaudeRoute `json:",omitzero"`
	Multiple bool        `json:",omitempty"`
}

func (s *ClaudeRouteSummary) add(route ClaudeRoute) {
	switch {
	case s.Multiple || s.Route == route:
	case s.Route == ClaudeRoute{}:
		s.Route = route
	default:
		*s = ClaudeRouteSummary{Multiple: true}
	}
}

// ClaudeState is what one read of a transcript leaves for the next: the route
// in force, and those that were named or taken so far.
type ClaudeState struct {
	Route   ClaudeRoute
	Summary ClaudeRouteSummary
}

// Answer notes that an answer took the route in force.
func (s *ClaudeState) Answer() { s.Summary.add(s.Route) }

// follow turns to the route that a row names, and reports whether it does.
func (s *ClaudeState) follow(row []byte) bool {
	route, ok := readClaudeRoute(row)
	if ok {
		s.Route = route
		s.Summary.add(route)
	}
	return ok
}

// ClaudePrefix is what the part of a transcript that was counted before its
// routes were read names of them. It does not look at the answers.
type ClaudePrefix struct {
	ClaudeState
	NeedsReplay bool // some request in it did not go through the login
	Rejections  []meter.LimitRejection
}

// ScanClaudePrefix reads that part once, without parsing every chat. The route
// is the one that the transcript starts with.
func ScanClaudePrefix(ctx context.Context, src io.Reader, route ClaudeRoute) (ClaudePrefix, error) {
	past := ClaudePrefix{Route: cmp.Or(route, ClaudeLogin)}
	var b meter.Batch
	err := readChatLines(ctx, src, &b, func(row []byte) {
		if past.follow(row) {
			past.NeedsReplay = past.NeedsReplay || past.Route.Connection != ClaudeLogin.Connection
			return
		}
		if !bytes.Contains(row, []byte(`"quotaLimits"`)) {
			return
		}
		var r claudeRecord
		if json.Unmarshal(row, &r) == nil {
			r.readRejection(&b, past.Route)
		}
	})
	past.Rejections = b.Rejections
	return past, err
}

// mergeClaudeRoute joins the routes of two parts of one answer, whatever their
// usage says. Once they disagree, no later part settles it.
func mergeClaudeRoute(current *meter.Event, next meter.Event) {
	if current.Connection == "" {
		current.Provider, current.Connection = next.Provider, next.Connection
		return
	}
	if next.Connection != "" && (current.Provider != next.Provider || current.Connection != next.Connection) {
		current.Provider, current.Connection = claudeConflicting.Provider, claudeConflicting.Connection
	}
}
