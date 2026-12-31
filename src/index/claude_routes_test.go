package index

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	customRow = `{"type":"api-request-route","provider":"customEndpoint","credential":"key"}` + "\n"
	loginRow  = `{"type":"api-request-route","provider":"anthropic","credential":"login"}` + "\n"
)

func answerRow(id string, minute int) string {
	return fmt.Sprintf(`{"type":"assistant","uuid":"row-%s","sessionId":"s-%s","timestamp":%q,"message":{"id":%q,"model":"m","usage":{"input_tokens":10,"output_tokens":1,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n",
		id, id, instant.Add(time.Duration(minute)*time.Minute).Format(time.RFC3339), id)
}

func refusalRow(minute int) string {
	at := instant.Add(time.Duration(minute) * time.Minute)
	return fmt.Sprintf(`{"type":"assistant","isApiErrorMessage":true,"sessionId":"s","timestamp":%q,"message":{"model":"<synthetic>"},"quotaLimits":{"status":"rejected","rateLimitType":"five_hour","resetsAt":%d}}`+"\n", at.Format(time.RFC3339), at.Add(time.Hour).Unix())
}

// claudeHome is the folder of Claude Code, with an index that scans it.
type claudeHome struct {
	*testing.T
	db    *Store
	root  string
	scan  scanner
	files []file
}

func newClaudeHome(t *testing.T) *claudeHome {
	h := &claudeHome{T: t, db: database(t), root: t.TempDir()}
	h.restart()
	return h
}

// fresh is a new index over the same folder and the same settings.
func (h *claudeHome) fresh() *claudeHome {
	h.Helper()
	again := &claudeHome{T: h.T, db: database(h.T), root: h.root}
	if data, err := os.ReadFile(filepath.Join(h.db.dir, meter.PreferencesFile)); err == nil {
		writeProfileFixture(h.T, filepath.Join(again.db.dir, meter.PreferencesFile), string(data))
	}
	again.restart()
	return again
}

func (h *claudeHome) restart() {
	h.Helper()
	var err error
	if h.scan, err = h.db.loadScanner(h.Context(), func() {}); err != nil {
		h.Fatal(err)
	}
}

func (h *claudeHome) path(name string) string {
	return filepath.Join(h.root, "project", filepath.FromSlash(name)+".jsonl")
}

func (h *claudeHome) write(name string, rows ...string) {
	h.Helper()
	writeProfileFixture(h.T, h.path(name), strings.Join(rows, ""))
}

func (h *claudeHome) add(name string, rows ...string) {
	h.Helper()
	before, err := os.ReadFile(h.path(name))
	if err != nil {
		h.Fatal(err)
	}
	h.write(name, append([]string{string(before)}, rows...)...)
}

func (h *claudeHome) remove(name string) {
	h.Helper()
	if err := os.Remove(h.path(name)); err != nil {
		h.Fatal(err)
	}
}

func (h *claudeHome) full() {
	h.Helper()
	h.files = h.scan.scan([]Root{{"claude", h.root}})
	h.run(h.files, scanFull)
}

func (h *claudeHome) hot(names ...string) {
	h.Helper()
	var files []file
	for _, name := range names {
		files = append(files, h.file(name))
	}
	h.run(files, scanHot)
}

func (h *claudeHome) run(files []file, mode scanMode) {
	h.Helper()
	if err := h.scan.runUpdate(h.Context(), files, mode); err != nil {
		h.Fatal(err)
	}
	for _, src := range h.scan.status.Sources {
		if src.Failed != 0 || src.Pending != 0 {
			h.Fatalf("%+v", src)
		}
	}
}

func (h *claudeHome) file(name string) file {
	return locateSourceFile(profileRoot{Root: Root{"claude", h.root}, id: profileID("claude", canonical(h.T, h.root))}, h.path(name))
}

func canonical(t *testing.T, path string) string {
	t.Helper()
	path, err := canonicalRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func (h *claudeHome) state(name string) stream { return h.scan.states[h.file(name).key] }

func (h *claudeHome) strings(query string, args ...any) []string {
	h.Helper()
	rows, err := h.db.db.QueryContext(h.Context(), query, args...)
	if err != nil {
		h.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			h.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		h.Fatal(err)
	}
	return out
}

func (h *claudeHome) exec(query string, args ...any) {
	h.Helper()
	if _, err := h.db.db.ExecContext(h.Context(), query, args...); err != nil {
		h.Fatal(err)
	}
}

// want compares the connection of each answer in the ledger.
func (h *claudeHome) want(what string, connections map[string]string) {
	h.Helper()
	got := map[string]string{}
	for id := range connections {
		got[id] = strings.Join(h.strings("SELECT connection FROM ledger WHERE id=?", "claude:"+meter.Hash(id)), ",")
	}
	if n := len(h.strings("SELECT id FROM ledger")); !reflect.DeepEqual(got, connections) || n != len(connections) {
		h.Fatalf("%s: %v in %d requests, want %v", what, got, n, connections)
	}
}

func (h *claudeHome) found() []string {
	h.Helper()
	r, err := h.db.Query(h.Context(), Request{Command: "discover", Now: instant.Add(time.Hour)})
	if err != nil {
		h.Fatal(err)
	}
	return names(r.Found)
}

func (h *claudeHome) inferred() int64 {
	h.Helper()
	return read(h.T, h.db, Filter{Subscription: "claude", Inferred: true}).Totals.Count
}

// uses are the connections that the index says were at work.
func (h *claudeHome) uses() []string {
	h.Helper()
	return h.strings("SELECT json_extract(u.value,'$.client')||'|'||json_extract(u.value,'$.connection') FROM observation,json_each(CAST(status AS TEXT),'$.used') u")
}

// replaced reads a file as the next scan would, without keeping the answer.
func (h *claudeHome) replaced(name string) (read, replace bool) {
	h.Helper()
	p := &updatePass{scanner: &h.scan, visited: map[string]bool{}}
	v := h.file(name)
	v.inherited = p.inheritedRoute(v, h.state(name))
	ch, err := readChange(h.Context(), v, h.state(name), nil)
	if err != nil {
		h.Fatal(name, err)
	}
	return ch != nil, ch != nil && ch.replace
}

// age turns the index into one of the version before, which took every answer
// of Claude Code for the login and noted its use without a connection.
func (h *claudeHome) age() {
	h.Helper()
	h.ageStates(func(*stream) {})
}

// ageMore goes back to a version that did not look for refusals either.
func (h *claudeHome) ageMore() {
	h.Helper()
	h.ageStates(func(st *stream) { st.ClaudeLimitsRead, st.Rejections = false, nil })
}

func (h *claudeHome) ageStates(more func(*stream)) {
	h.Helper()
	p := h.scan.prefs
	h.exec(`UPDATE facts SET provider='anthropic',connection='default',
 raw=CAST(json_replace(CAST(raw AS TEXT),'$.provider','anthropic','$.connection','default') AS BLOB)`)
	for key, st := range h.scan.states {
		st.ClaudeRouteRead, st.ClaudeRoute, st.ClaudeRouteSummary, st.ClaudeInherited = false, adapter.ClaudeRoute{}, adapter.ClaudeRouteSummary{}, adapter.ClaudeRoute{}
		more(&st)
		data, err := json.Marshal(st)
		if err != nil {
			h.Fatal(err)
		}
		h.exec("UPDATE streams SET state=? WHERE file=?", data, key)
	}
	for _, prefs := range []meter.Preferences{{Bindings: []meter.Binding{{Client: "codex", Connection: "x", From: instant}}}, p} {
		if err := h.db.commit(h.Context(), nil, h.scan.status, prefs, true); err != nil {
			h.Fatal(err)
		}
	}
	used, err := json.Marshal([]Use{{Client: "claude", Last: instant}})
	if err != nil {
		h.Fatal(err)
	}
	h.exec("UPDATE observation SET status=CAST(json_set(CAST(status AS TEXT),'$.used',json(?)) AS BLOB)", string(used))
	h.restart()
	if got := h.uses(); !slices.Equal(got, []string{"claude|"}) {
		h.Fatal(got)
	}
}

// dump is all that an index holds of its files, besides when it was written.
func (h *claudeHome) dump() []string {
	h.Helper()
	out := h.strings("SELECT 'found '||coalesce(group_concat(value),'') FROM (SELECT u.value FROM observation,json_each(CAST(status AS TEXT),'$.used') u)")
	for _, table := range []string{"facts", "ledger", "links", "streams"} {
		columns := h.strings("SELECT quote(name) FROM pragma_table_info(?)", table)
		for i := range columns {
			columns[i] = `quote("` + strings.Trim(columns[i], "'") + `")`
		}
		out = append(out, h.strings("SELECT '"+table+" '||"+strings.Join(columns, "||' '||")+" AS row FROM "+table+" ORDER BY row")...)
	}
	return append(out, fmt.Sprint(h.found(), h.inferred()), fmt.Sprintf("%+v", read(h.T, h.db, Filter{}).Totals.Tokens))
}

func (h *claudeHome) equalsFresh(what string) {
	h.Helper()
	fresh := h.fresh()
	fresh.full()
	got, want := h.dump(), fresh.dump()
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i] != want[i] {
			h.Fatalf("%s: row %d\n%v\nof a fresh index\n%v", what, i, got[min(i, len(got)-1)], want[min(i, len(want)-1)])
		}
	}
}

func TestClaudeRouteDecidesTheConnection(t *testing.T) {
	h := newClaudeHome(t)
	h.write("a", answerRow("old", 1), customRow, answerRow("custom", 2), loginRow, answerRow("login", 3))
	h.full()
	h.want("one read", map[string]string{"old": "default", "custom": "custom-endpoint", "login": "default"})
	if h.inferred() != 2 || !slices.Equal(h.found(), []string{"claude"}) {
		t.Fatal(h.inferred(), h.found())
	}
	h.equalsFresh("one read")
}

// The route can be all that is new when a log is read, and the answer can come
// with the next read or after a restart.
func TestClaudeRouteWaitsForItsAnswer(t *testing.T) {
	h := newClaudeHome(t)
	h.write("a", answerRow("old", 1))
	h.full()
	h.add("a", customRow)
	h.hot("a")
	h.want("the route alone", map[string]string{"old": "default"})
	if st := h.state("a"); st.ClaudeRoute.Connection != "custom-endpoint" || !st.ClaudeRouteSummary.Multiple {
		t.Fatalf("%+v", st)
	}
	h.restart()
	h.add("a", answerRow("custom", 2))
	if _, replace := h.replaced("a"); replace {
		t.Fatal("a known route needs no second look at the log")
	}
	h.full()
	h.want("the answer", map[string]string{"old": "default", "custom": "custom-endpoint"})
	h.add("a", loginRow, answerRow("login", 3))
	h.hot("a")
	if st := h.state("a"); !st.ClaudeRouteSummary.Multiple || st.ClaudeRoute != adapter.ClaudeLogin {
		t.Fatalf("%+v", st)
	}
	h.equalsFresh("three reads")
}

func TestClaudeRouteUpgrade(t *testing.T) {
	for _, c := range []struct {
		name    string
		rows    []string
		replace bool
		want    map[string]string
		found   []string
		refused int
	}{
		{"no route", []string{answerRow("a", 1), refusalRow(2)}, false, map[string]string{"a": "default"}, []string{"claude"}, 1},
		{"login", []string{loginRow, answerRow("a", 1), refusalRow(2)}, false, map[string]string{"a": "default"}, []string{"claude"}, 1},
		{"custom endpoint", []string{customRow, answerRow("a", 1), refusalRow(2)}, true, map[string]string{"a": "custom-endpoint"}, nil, 0},
		{"custom, then login", []string{customRow, answerRow("a", 1), refusalRow(2), loginRow, answerRow("b", 3), refusalRow(4)}, true, map[string]string{"a": "custom-endpoint", "b": "default"}, []string{"claude"}, 1},
		{"custom without an answer", []string{answerRow("a", 1), customRow}, true, map[string]string{"a": "default"}, []string{"claude"}, 0},
		{"unfinished last line", []string{answerRow("a", 1), customRow[:20]}, false, map[string]string{"a": "default"}, []string{"claude"}, 0},
		{"custom with an unfinished last line", []string{customRow, answerRow("a", 1), loginRow[:20]}, true, map[string]string{"a": "custom-endpoint"}, nil, 0},
		{"empty log", nil, true, map[string]string{}, nil, 0},
		{"only an unfinished line", []string{customRow[:20]}, true, map[string]string{}, nil, 0},
	} {
		for name, age := range map[string]func(*claudeHome){"with refusals": (*claudeHome).age, "without refusals": (*claudeHome).ageMore} {
			t.Run(c.name+" "+name, func(t *testing.T) {
				h := newClaudeHome(t)
				h.write("a", c.rows...)
				h.full()
				age(h)
				if again, replace := h.replaced("a"); !again || replace != c.replace {
					t.Fatalf("the upgrade reads %t, all of it %t", again, replace)
				}
				h.full()
				h.want("upgraded", c.want)
				if got := h.found(); !slices.Equal(got, c.found) {
					t.Fatalf("found %q", got)
				}
				if st := h.state("a"); !st.ClaudeRouteRead || !st.ClaudeLimitsRead || len(st.Rejections) != c.refused {
					t.Fatalf("%+v", st)
				}
				if again, _ := h.replaced("a"); again {
					t.Fatal("the second pass reads the log again")
				}
				h.equalsFresh("upgraded")
				h.restart()
				h.add("a", "\n", customRow, answerRow("tail", 9))
				h.full()
				h.equalsFresh("upgraded, restarted and appended")
			})
		}
	}
}

// One read can bring the upgrade and the rows that came after the old version.
func TestClaudeRouteUpgradeWithATail(t *testing.T) {
	h := newClaudeHome(t)
	h.write("login", loginRow, answerRow("a", 1), refusalRow(2))
	h.write("custom", customRow, answerRow("b", 1))
	h.full()
	h.ageMore()
	h.add("login", customRow, refusalRow(3), answerRow("c", 4))
	h.add("custom", answerRow("d", 5))
	for name, want := range map[string]bool{"login": false, "custom": true} {
		if _, replace := h.replaced(name); replace != want {
			t.Fatalf("%s is read again: %t", name, replace)
		}
	}
	h.full()
	h.want("both", map[string]string{"a": "default", "b": "custom-endpoint", "c": "custom-endpoint", "d": "custom-endpoint"})
	if st := h.state("login"); len(st.Rejections) != 1 || !st.ClaudeRouteSummary.Multiple {
		t.Fatalf("%+v", st)
	}
	h.equalsFresh("upgraded with a tail")
}

func TestClaudeBindingsFollowTheRoute(t *testing.T) {
	h := newClaudeHome(t)
	h.write("a", answerRow("old", 1), customRow, answerRow("custom", 2),
		`{"type":"api-request-route","provider":"anthropic","credential":"apiKey"}`+"\n", answerRow("key", 3), loginRow, answerRow("login", 4))
	bind := func(connection, subscription string) meter.Binding {
		return meter.Binding{Client: "claude", Connection: connection, From: instant, Subscription: subscription, Kind: "included"}
	}
	settings, err := json.Marshal(meter.Preferences{Bindings: []meter.Binding{bind("default", "claude"), bind("custom-endpoint", "deepseek")}})
	if err != nil {
		t.Fatal(err)
	}
	writeProfileFixture(t, filepath.Join(h.db.dir, meter.PreferencesFile), string(settings))
	h.full()
	h.age()
	if got := read(t, h.db, Filter{Subscription: "claude"}).Totals.Count; got != 4 {
		t.Fatal("the old index does not show the bug", got)
	}
	h.full()
	for sub, want := range map[string]int64{"claude": 2, "deepseek": 1, "unknown": 1} {
		if got := read(t, h.db, Filter{Subscription: sub}).Totals.Count; got != want {
			t.Errorf("%s has %d requests, want %d", sub, got, want)
		}
	}
	h.equalsFresh("bound")
}

func TestLegacyUseIsFoundBeforeTheFirstScan(t *testing.T) {
	h := newClaudeHome(t)
	h.write("a", answerRow("a", 1))
	h.full()
	h.age()
	if got := h.found(); !slices.Equal(got, []string{"claude"}) {
		t.Fatal(got)
	}
	if got := h.scan.used.list(); len(got) != 1 || got[0].Connection != "default" || !got[0].Last.Equal(instant.Add(time.Minute)) {
		t.Fatal(got)
	}
	// A commit without a scanner mends the list as well.
	if err := h.db.commit(t.Context(), nil, Status{Used: []Use{{Client: "claude", Last: instant}}}, h.scan.prefs, false); err != nil {
		t.Fatal(err)
	}
	if got := h.uses(); !slices.Equal(got, []string{"claude|default"}) {
		t.Fatal(got)
	}
}
