// Command synth is an adapter for a tool that does not exist. It names people
// and folders wherever the protocol has room for that, and the file "fault"
// makes it misbehave. The file "quota" has words for what its quotas are like:
//
//	all      every kind of reading, and not only a window
//	builtin  it also offers a quota that it asks for with the login of OpenCode
//	limited  the service has had enough for two minutes
//	another  somebody else has signed in
//	unnamed  two profiles have a quota, and nobody knows whose
//
// An online query knocks at the address in the file "service", if there is one.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	person  = "secret-person@example.com"
	folder  = "/Users/secret-person/private-project"
	perPage = 2
)

type object map[string]any

type request struct {
	Op         string
	Client     string
	Builtin    string `json:"builtin_client"`
	Profile    string
	AccountRef string `json:"account_ref"`
	SnapshotID string `json:"snapshot_id"`
	Cursor     struct {
		Offset int
		Token  string
	}
	ReadScopes []struct{ Path string } `json:"read_scopes"`
}

type record struct {
	ID     string
	Input  int64
	Output int64
	At     time.Time
}

var out = json.NewEncoder(os.Stdout)

func say(v object) {
	if out.Encode(v) != nil {
		os.Exit(1)
	}
}

func main() {
	var req request
	if err := json.NewDecoder(os.Stdin).Decode(&req); err != nil {
		os.Exit(1)
	}
	dir := req.ReadScopes[0].Path
	raw, _ := read(dir, "fault")
	fault := strings.TrimSpace(string(raw))
	fmt.Fprintln(os.Stderr, "stderr names", person)
	switch {
	case fault == "crash":
		os.Exit(3)
	case req.Op == "discover":
		discover(dir, fault, words(dir))
	case req.Op == "usage" && req.Client == "ide" && req.Profile == person:
		incremental(req, records(dir, "ide.jsonl"), fault)
	case req.Op == "usage" && req.Client == "cli" && req.Profile == folder:
		snapshot(req, records(dir, "cli.jsonl"), fault)
	case !knows(req, words(dir)):
		os.Exit(2)
	case req.Op == "quota.local":
		local(req, words(dir))
	case req.Op == "quota.active":
		active(req, dir, words(dir))
	default:
		os.Exit(2)
	}
}

func words(dir string) []string {
	data, _ := read(dir, "quota")
	return strings.Fields(string(data))
}

// knows reports a quota that was offered, under the names that only this program
// gives its profiles and logins.
func knows(req request, how []string) bool {
	if slices.Contains(how, "unnamed") {
		return req.Client == "ide" && slices.Contains(unnamed, req.Profile) && req.AccountRef == ""
	}
	if req.Builtin != "" {
		return req.Builtin == "opencode" && req.Profile == "main" && req.AccountRef == person
	}
	return req.Client == "ide" && req.Profile == person && req.AccountRef == person
}

// local tells what lay in a file for a minute.
func local(req request, how []string) {
	at := time.Now().UTC().Add(-time.Minute)
	window(req.AccountRef, 40+extra(req), at)
	if slices.Contains(how, "all") {
		others(req.AccountRef, at)
	}
	say(object{"type": "done", "status": "ok"})
}

func active(req request, dir string, how []string) {
	if address, err := read(dir, "service"); err == nil {
		knock(string(address))
	}
	subject := os.Getenv("SYNTH_API_KEY")
	switch {
	case subject == "":
		say(object{"type": "done", "status": "missing_key"})
		return
	case slices.Contains(how, "limited"):
		say(object{"type": "done", "status": "rate_limited", "retry_after_seconds": 120})
		return
	case slices.Contains(how, "another"):
		subject += "-another"
	}
	at := time.Now().UTC()
	window(req.AccountRef, 50+extra(req), at)
	if slices.Contains(how, "all") {
		others(req.AccountRef, at)
	}
	say(object{"type": "done", "status": "ok", "subject_ref": subject})
}

// unnamed are the profiles of people who have no name.
var unnamed = []string{"home", "work"}

// extra is what one of them has used more than the other.
func extra(req request) float64 {
	if req.Profile == unnamed[1] {
		return 5
	}
	return 0
}

// others are the readings that are no window.
func others(account string, at time.Time) {
	for _, one := range []object{
		{"kind": "balance", "pool": "wallet", "label": "Wallet", "currency": "CNY", "remaining": 86.5, "total_amount": 100},
		{"kind": "budget", "pool": "monthly", "label": "Monthly budget", "currency": "USD", "used_amount": 42, "limit_amount": 60, "resets_at": at.Truncate(time.Hour).Add(200 * time.Hour)},
		{"kind": "inventory", "pool": "resets", "reset_type": "weekly", "available": 2, "expiries": []time.Time{at.Truncate(time.Hour).Add(30 * time.Hour)}},
	} {
		one["type"], one["account_ref"], one["subscription"], one["as_of"] = "observation", account, "pro", at
		say(one)
	}
}

func discover(dir, fault string, how []string) {
	say(object{"type": "profile", "client": "ide", "profile": person, "name": "Work"})
	say(object{"type": "profile", "client": "cli", "profile": folder, "name": person})
	say(object{"type": "connection", "client": "ide", "profile": person, "connection": "default", "provider": "alpha"})
	say(object{"type": "connection", "client": "cli", "profile": folder, "connection": "team", "provider": "beta", "model": "synth-2"})
	say(object{"type": "connection", "builtin_client": "opencode", "connection": "synth", "provider": "alpha"})
	say(object{"type": "subscription_hint", "client": "ide", "profile": person, "subscription": "pro", "account_ref": person})
	say(object{"type": "subscription_hint", "client": "cli", "profile": folder, "subscription": "team", "account_ref": folder})
	say(object{"type": "subscription_hint", "builtin_client": "opencode", "connection": "synth", "subscription": "pro"})
	if slices.Contains(how, "unnamed") {
		for _, profile := range unnamed {
			say(object{"type": "quota_offer", "client": "ide", "profile": profile, "subscription": "pro"})
		}
	} else {
		say(object{"type": "quota_offer", "client": "ide", "profile": person, "subscription": "pro", "account_ref": person})
	}
	if slices.Contains(how, "builtin") {
		say(object{"type": "quota_offer", "builtin_client": "opencode", "profile": "main", "subscription": "pro", "account_ref": person})
	}
	say(object{"type": "watch_path", "path": dir})
	if fault == "impostor" {
		say(object{"type": "subscription_hint", "client": "ide", "subscription": "claude"})
	}
	say(object{"type": "done"})
}

func read(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(name)
}

func records(dir, name string) []record {
	data, err := read(dir, name)
	if err != nil {
		os.Exit(1)
	}
	var list []record
	for line := range bytes.Lines(data) {
		var r record
		if json.Unmarshal(line, &r) == nil && r.ID != "" {
			list = append(list, r)
		}
	}
	return list
}

func event(r record, connection, provider, account string) object {
	return object{
		"type": "usage", "id": r.ID, "session_ref": folder + "/session", "project_path": folder, "account_ref": account, "creator_ref": person,
		"provider": provider, "connection": connection, "model": "synth-1", "version": "1.0", "at": r.At,
		"input_tokens": r.Input, "output_tokens": r.Output, "cache_read_tokens": r.Input / 2, "output_ms": 900, "elapsed_ms": 1200, "to_first_ms": 300,
	}
}

// incremental goes on after so many records.
func incremental(req request, list []record, fault string) {
	from := min(req.Cursor.Offset, len(list))
	to := min(from+perPage, len(list))
	for _, r := range list[from:to] {
		e := event(r, "default", "alpha", person)
		switch fault {
		case "tokens":
			e["output_tokens"] = -5
		case "paths":
			e["model"], e["version"], e["connection"] = "C:/Users/secret-person/.ssh/id_rsa", "C:/Users/secret-person/v", "Users/secret-person/private/key"
		case "field":
			e[person] = 1
		}
		say(e)
	}
	if fault == "network" {
		say(object{"type": "gap", "reason": reach(req.ReadScopes[0].Path), "count": 1})
	}
	if to == len(list) {
		window(person, 25, time.Now().UTC())
		say(object{
			"type": "observation", "kind": "balance", "client": "ide", "profile": person, "account_ref": person, "subscription": "pro",
			"pool": "credits", "as_of": time.Now().UTC(), "currency": "USD", "remaining": 12.5, "total_amount": 20,
		})
	}
	say(object{"type": "done", "mode": "incremental", "next_cursor": object{"offset": to}, "complete": to == len(list)})
}

func window(account string, used float64, at time.Time) {
	say(object{
		"type": "observation", "kind": "window", "account_ref": account, "subscription": "pro", "pool": "requests",
		"as_of": at, "resets_at": time.Now().UTC().Truncate(time.Hour).Add(48 * time.Hour), "window_minutes": 10080, "used_percent": used, "fixed_reset": true,
	})
}

// snapshot tells everything each time, in two answers.
func snapshot(req request, list []record, fault string) {
	id, half := fmt.Sprintf("s%d", len(list)), len(list)/2
	if req.Cursor.Token == "" {
		for _, r := range list[:half] {
			say(event(r, "team", "beta", folder))
		}
		say(object{"type": "done", "mode": "snapshot", "snapshot_id": id, "next_cursor": object{"token": "second"}, "complete": false})
		return
	}
	for _, r := range list[half:] {
		say(event(r, "team", "beta", folder))
	}
	switch fault {
	case "truncated":
		return // the last line never comes
	case "another":
		id = "other"
	}
	say(object{"type": "done", "mode": "snapshot", "snapshot_id": id, "complete": true})
}

// reach tries the address in a file and says whether anybody answered.
func reach(dir string) string {
	address, _ := read(dir, "address")
	if !knock(string(address)) {
		return "network_blocked"
	}
	return "network_open"
}

func knock(address string) bool {
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "tcp", strings.TrimSpace(address))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
