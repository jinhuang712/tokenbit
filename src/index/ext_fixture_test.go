package index

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// register adds and enables an adapter with a client "app". Its program is
// never started in these tests.
func register(t *testing.T, db *Store, id string) adapter.RegisteredAdapter {
	t.Helper()
	return registerAble(t, db, id)
}

// registerAble also gives it other capabilities.
func registerAble(t *testing.T, db *Store, id string, more ...string) adapter.RegisteredAdapter {
	t.Helper()
	called := meter.LocalizedText{EN: id}
	m := adapter.Manifest{
		Protocol: 1, ID: id, Version: "1", Name: called, Entrypoint: []string{"adapter"}, Capabilities: append([]string{adapter.CapDiscover, adapter.CapUsage}, more...),
		UsageModes: []string{adapter.ModeIncremental, adapter.ModeSnapshot}, Clients: []adapter.ManifestClient{{ID: "app", Name: called}, {ID: "cli", Name: called}},
		Subscriptions: []adapter.ManifestSubscription{{ID: "pro", Name: called}}, Candidates: []adapter.ManifestCandidate{{Client: "app", Subscription: "pro"}},
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	dir, name := t.TempDir(), "adapter"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	writeProfileFixture(t, filepath.Join(dir, adapter.ManifestFile), string(data))
	program(t, filepath.Join(dir, name), []byte("none"))
	if _, err := adapter.AddAdapter(db.dir, dir, adapter.Copied); err != nil {
		t.Fatal(err)
	}
	reg, err := adapter.EnableAdapter(db.dir, id)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// fakeReader stands in for the program of an adapter.
type fakeReader struct {
	reg    adapter.RegisteredAdapter
	looks  chan string // the ID, each time that it looks
	during func(ctx context.Context)
	watch  string
	found  []adapter.ProfileDiscovery // the profile p of the client app without any
	usage  func(adapter.UsageRequest) (adapter.UsageResult, error)
}

func (f *fakeReader) Descriptor() meter.Catalog { return f.reg.Manifest.Catalog() }

func (f *fakeReader) Discover(ctx context.Context) (adapter.DiscoveryResult, error) {
	if f.during != nil {
		f.during(ctx)
	}
	f.looks <- f.reg.ID
	found := f.found
	if found == nil {
		found = []adapter.ProfileDiscovery{{Client: "ext." + f.reg.ID + ".app", Profile: "p"}}
	}
	return adapter.DiscoveryResult{Profiles: found, WatchPaths: []string{f.watch}}, ctx.Err()
}

func (f *fakeReader) ReadUsage(_ context.Context, req adapter.UsageRequest) (adapter.UsageResult, error) {
	if f.usage != nil {
		return f.usage(req)
	}
	return adapter.UsageResult{Mode: adapter.ModeIncremental, NextCursor: req.Cursor, Complete: true}, nil
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: " + what)
		}
	}
}

func usageEvent(id string, tokens int64) meter.Event {
	e := event("ext:acme:app:p:"+id, tokens, 0)
	e.Client, e.Profile, e.Connection = "ext.acme.app", "p", "default"
	return e
}

// told is an adapter that gives these pages, one after the other.
func told(t *testing.T, db *Store, reg adapter.RegisteredAdapter, pages ...adapter.UsageResult) error {
	t.Helper()
	asked := 0
	reader := &fakeReader{reg: reg, looks: make(chan string, 1), usage: func(adapter.UsageRequest) (adapter.UsageResult, error) {
		asked++
		return pages[min(asked, len(pages))-1], nil
	}}
	return db.syncAdapter(t.Context(), reg, reader, nil).failure()
}

func refusal(minute int) meter.LimitRejection {
	return meter.LimitRejection{Client: "ext.acme.app", Origin: "adapter", Profile: "p", AsOf: instant.Add(time.Duration(minute) * time.Minute)}
}

// missing is what the report says of the gaps and the refusals of adapters.
func missing(t *testing.T, db *Store) (gaps, refusals int) {
	t.Helper()
	r, err := db.Query(t.Context(), Request{Command: "discover", Now: instant.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	return r.Coverage.Reasons["odd"], len(r.Rejections)
}

func wantMissing(t *testing.T, db *Store, what string, gaps, refusals int) {
	t.Helper()
	if g, r := missing(t, db); g != gaps || r != refusals {
		t.Fatalf("%s: %d gaps and %d refusals, want %d and %d", what, g, r, gaps, refusals)
	}
}

func prepared(t *testing.T) (*Store, adapter.RegisteredAdapter) {
	t.Helper()
	db := database(t)
	reg := register(t, db, "acme")
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	return db, reg
}

// handOver has the index take lines as the command leaves them in the inbox.
func handOver(t *testing.T, db *Store, reg adapter.RegisteredAdapter, lines ...string) {
	t.Helper()
	usage, err := adapter.DecodeIngest(reg, []byte(strings.Join(append(lines, `{"type":"done","mode":"incremental","complete":true}`), "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if err = adapter.QueueUsage(db.dir, reg.ID, usage); err != nil {
		t.Fatal(err)
	}
	takeAll(t, db)
}

func takeAll(t *testing.T, db *Store) {
	t.Helper()
	all, err := adapter.LoadRegistry(db.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.takeInbox(t.Context(), all); err != nil {
		t.Fatal(err)
	}
}

// wantNoTrace looks at the index and at every answer for a text.
func wantNoTrace(t *testing.T, db *Store, secret string) {
	t.Helper()
	if _, err := db.db.ExecContext(t.Context(), "PRAGMA wal_checkpoint(PASSIVE)"); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(db.dir, "usage-v3.db*"))
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, name := range files {
		if bytes.Contains(fileOf(t, name), []byte(secret)) {
			t.Errorf("%s holds it", filepath.Base(name))
		}
	}
	for _, command := range []string{"usage", "discover", "models", "status", "windows"} {
		for _, group := range []string{"", "model", "connection", "provider"} {
			if group != "" && command != "usage" {
				continue
			}
			r, err := db.Query(t.Context(), Request{Command: command, Group: group, Now: instant.Add(time.Hour)})
			if err != nil {
				t.Fatal(command, err)
			}
			if data, err := json.Marshal(r); err != nil || bytes.Contains(data, []byte(secret)) {
				t.Errorf("%s %s tells it (%v)", command, group, err)
			}
		}
	}
	states, err := db.AdapterStates(t.Context())
	if data, failed := json.Marshal(states); err != nil || failed != nil || bytes.Contains(data, []byte(secret)) {
		t.Error("the state of the adapter tells it", err, failed)
	}
}

func turnOff(t *testing.T, db *Store, clients string) {
	t.Helper()
	writeProfileFixture(t, filepath.Join(db.dir, meter.PreferencesFile), `{"disabled":[`+clients+`],"bindings":[],"payments":[],"prices":[],"windows":[],"notifications":true}`)
}

func handed(id, client string) string {
	return fmt.Sprintf(`{"type":"usage","id":%q,"client":%q,"profile":"p","at":"2026-01-06T13:00:00Z","input_tokens":5}`, id, client)
}

// stateOf finds what doctor says of a client of the adapter acme.
func stateOf(t *testing.T, db *Store, client string) AdapterSource {
	t.Helper()
	states, err := db.AdapterStates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range states {
		for _, one := range state.Sources {
			if one.Client == client {
				return one
			}
		}
	}
	return AdapterSource{}
}

// pair is an adapter with two profiles, of which one can break.
func pair(reg adapter.RegisteredAdapter, broken *bool, read map[string]int) *fakeReader {
	return &fakeReader{
		reg: reg, looks: make(chan string, 64), found: []adapter.ProfileDiscovery{{Client: "ext.acme.app", Profile: "bad"}, {Client: "ext.acme.app", Profile: "good"}},
		usage: func(req adapter.UsageRequest) (adapter.UsageResult, error) {
			read[req.Profile]++
			if req.Profile == "bad" && *broken {
				return adapter.UsageResult{}, adapter.ErrAdapterFailed
			}
			return adapter.UsageResult{Mode: adapter.ModeIncremental, NextCursor: req.Cursor, Complete: true}, nil
		},
	}
}

// inFolder reads and writes in the folder of a file, and nowhere else. Who
// asks closes it at once: Windows does not rename a folder that is open.
func inFolder(t *testing.T, name string) (*os.Root, string) {
	t.Helper()
	root, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		t.Fatal(err)
	}
	return root, filepath.Base(name)
}

func fileOf(t *testing.T, name string) []byte {
	t.Helper()
	root, base := inFolder(t, name)
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func program(t *testing.T, name string, data []byte) {
	t.Helper()
	root, base := inFolder(t, name)
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(base, data, 0o700); err != nil {
		t.Fatal(err)
	}
}
