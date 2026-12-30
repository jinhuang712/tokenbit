package index

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const parentLog, childLog = "one", "one/subagents/agent"

// touch gives a log its place among the recent ones.
func (h *claudeHome) touch(name string, minute int) {
	h.Helper()
	at := instant.Add(time.Duration(minute) * time.Minute)
	if err := os.Chtimes(h.path(name), at, at); err != nil {
		h.Fatal(err)
	}
}

func TestSubagentLayout(t *testing.T) {
	root := filepath.Join(t.TempDir(), "subagents") // a folder above the profile says nothing
	const none, orphan = "", "without a parent"
	for path, want := range map[string]string{
		"project/s.jsonl":                                      none,
		"s.jsonl":                                              none,
		"project/s/elsewhere/a.jsonl":                          none,
		"project/s/subagents.jsonl":                            none,
		"project/s/subagents/a.jsonl":                          "project/s.jsonl",
		"s/subagents/a.jsonl":                                  "s.jsonl",
		"project/s/subagents/workflows/wf_1/agent-a.jsonl":     "project/s.jsonl",
		"project/s/subagents/deeper/a.jsonl":                   "project/s.jsonl",
		"project/s/subagents/a/subagents/b.jsonl":              "project/s/subagents/a.jsonl",
		"project/s/subagents/a/subagents/workflows/wf/b.jsonl": "project/s/subagents/a.jsonl",
		"project/subagents/subagents/subagents/odd.jsonl":      "project/subagents/subagents.jsonl",
		"subagents/a.jsonl":                                    orphan, // its parent would stand outside
		"subagents/workflows/wf_1/agent-a.jsonl":               orphan,
	} {
		for _, extra := range []bool{false, true} {
			profile := profileRoot{Root: Root{"claude", root}, id: "p", extra: extra}
			f := locateSourceFile(profile, filepath.Join(root, filepath.FromSlash(path)))
			if f.subagent != (want != none) || (f.parent != nil) != (want != none && want != orphan) {
				t.Errorf("%s: subagent %t of %+v", path, f.subagent, f.parent)
			}
			if f.parent == nil {
				continue
			}
			parent := filepath.Join(root, filepath.FromSlash(want))
			writeProfileFixture(t, parent, "")
			files, _ := inventory(profile)
			i := slices.IndexFunc(files, func(v file) bool { return v.path == parent })
			if i < 0 || f.parent.key != files[i].key || f.parent.path != parent || f.parent.profile != "p" || f.parent.extraProfile != extra {
				t.Errorf("%s: %+v", path, f.parent)
			}
		}
	}
	if f := locateSourceFile(profileRoot{Root: Root{"codex", root}}, filepath.Join(root, "s", "subagents", "a.jsonl")); f.subagent || f.parent != nil {
		t.Error("a log of Codex is a subagent")
	}
}

// The agents of a workflow have their logs further down.
func TestWorkflowSubagent(t *testing.T) {
	const agent = "one/subagents/workflows/wf_1/agent-a"
	h := newClaudeHome(t)
	h.write(parentLog, customRow, answerRow("p", 1))
	h.write(agent, answerRow("w", 2))
	stray := filepath.Join(h.root, "subagents", "workflows", "wf_2", "agent-b.jsonl")
	writeProfileFixture(t, stray, answerRow("b", 3))
	h.full()
	check := func(what string) {
		t.Helper()
		h.want(what, map[string]string{"p": "custom-endpoint", "w": "custom-endpoint", "b": "other"})
		r := read(t, h.db, Filter{Connection: "custom-endpoint", Provider: "unknown"})
		if r.Totals.Count != 2 || h.inferred() != 0 || len(h.found()) != 0 || slices.Contains(h.uses(), "claude|default") {
			t.Fatal(what, r.Totals.Count, h.inferred(), h.found(), h.uses())
		}
		h.equalsFresh(what)
	}
	check("read")
	h.age()
	if h.inferred() != 3 {
		t.Fatal("the old index does not show the bug", h.inferred())
	}
	h.full()
	check("upgraded")
	h.add(parentLog, loginRow)
	h.hot(parentLog)
	h.want("changed", map[string]string{"p": "custom-endpoint", "w": "multiple", "b": "other"})
}

func TestParentsAreReadBeforeTheirSubagents(t *testing.T) {
	h := newClaudeHome(t)
	for i, name := range []string{"one", "one/subagents/a", "two", "one/subagents/b", "three", "three/subagents/c", "four", "five/subagents/d"} {
		h.write(name)
		h.touch(name, i)
	}
	var got []string
	queue := h.scan.scan([]Root{{"claude", h.root}})
	for _, v := range queue {
		got = append(got, filepath.Base(v.path[:len(v.path)-len(".jsonl")]))
	}
	// The six newest are the hot ones.
	if want := []string{"four", "three", "two", "d", "c", "b", "one", "a"}; !slices.Equal(got, want) {
		t.Fatalf("read %q, want %q", got, want)
	}
	h.files = queue
	h.run(h.files, scanFull)
}

func TestSubagentStartsWithTheRouteOfItsParent(t *testing.T) {
	bedrock := `{"type":"api-request-route","provider":"bedrock"}` + "\n"
	for _, c := range []struct {
		name   string
		parent []string
		child  []string
		want   string
	}{
		{"parent without a route", nil, nil, "default"},
		{"login", []string{loginRow}, nil, "default"},
		{"custom endpoint", []string{customRow, customRow}, nil, "custom-endpoint"},
		{"several routes", []string{customRow, loginRow}, nil, "multiple"},
		{"a route of its own", []string{customRow}, []string{bedrock}, "amazon-bedrock"},
	} {
		for _, first := range []string{parentLog, childLog} {
			t.Run(c.name+", newest "+first, func(t *testing.T) {
				h := newClaudeHome(t)
				h.write(parentLog, append(c.parent, answerRow("p", 1))...)
				h.write(childLog, append(c.child, answerRow("c", 2))...)
				h.touch(parentLog, 1)
				h.touch(childLog, 1)
				h.touch(first, 2)
				h.full()
				all := map[string]string{"p": h.state(parentLog).ClaudeRoute.Connection, "c": c.want}
				if c.name == "several routes" {
					all["p"] = "default" // its answer comes after both
				}
				h.want("full scan", all)
				h.equalsFresh("full scan")

				// A subagent that a hot scan sees first has its parent read before.
				again := h.fresh()
				again.files = again.scan.scan([]Root{{"claude", h.root}})
				if err := again.scan.runUpdate(t.Context(), []file{again.file(childLog)}, scanHot); err != nil {
					t.Fatal(err)
				}
				again.want("hot scan", all)
				again.run(again.files, scanFull)
				again.equalsFresh("hot scan, then a full one")
			})
		}
	}
}

// scans are the ways in which a change of the parent comes to light.
var scans = map[string]func(*claudeHome){
	"full":             (*claudeHome).full,
	"hot parent":       func(h *claudeHome) { h.hot(parentLog) },
	"hot subagent":     func(h *claudeHome) { h.hot(childLog) },
	"after a restart":  func(h *claudeHome) { h.restart(); h.full() },
	"both, child last": func(h *claudeHome) { h.hot(parentLog, childLog) },
}

func TestChangedParentRereadsItsSubagents(t *testing.T) {
	for name, scan := range scans {
		t.Run(name, func(t *testing.T) {
			h := newClaudeHome(t)
			h.write(parentLog, `{"type":"user"}`+"\n")
			h.write(childLog, answerRow("c", 2))
			h.write("other/subagents/agent", answerRow("o", 2))
			h.write("other", loginRow)
			h.full()
			revision := read(t, h.db, Filter{}).Revision
			h.hot(parentLog, childLog)
			if again := read(t, h.db, Filter{}).Revision; again != revision {
				t.Fatal("an unchanged subagent is read again")
			}
			if !slices.Equal(h.found(), []string{"claude"}) {
				t.Fatal(h.found())
			}
			h.add(parentLog, customRow, answerRow("p", 1))
			scan(h)
			h.want("custom endpoint", map[string]string{"p": "custom-endpoint", "c": "custom-endpoint", "o": "default"})
			h.add(parentLog, loginRow)
			scan(h)
			h.want("both", map[string]string{"p": "custom-endpoint", "c": "multiple", "o": "default"})
			if h.inferred() != 1 {
				t.Fatal(h.inferred())
			}
			h.equalsFresh("changed twice")
		})
	}
}

// An answer from before the first route is one through the login, and a
// subagent of that time is no more certain than one of a later time.
func TestParentAnsweredBeforeItsFirstRoute(t *testing.T) {
	start := func(t *testing.T, rows ...string) *claudeHome {
		h := newClaudeHome(t)
		h.write(parentLog, append([]string{answerRow("p", 1)}, rows...)...)
		h.write(childLog, answerRow("c", 2))
		h.full()
		return h
	}
	check := func(h *claudeHome) {
		h.Helper()
		h.want("both", map[string]string{"p": "default", "c": "multiple"})
		h.equalsFresh("both")
	}
	t.Run("one read", func(t *testing.T) { check(start(t, customRow)) })
	for name, scan := range scans {
		t.Run(name, func(t *testing.T) {
			h := start(t)
			h.want("the login", map[string]string{"p": "default", "c": "default"})
			h.add(parentLog, customRow)
			scan(h)
			check(h)
		})
	}
	t.Run("upgrade with the route", func(t *testing.T) {
		h := start(t)
		h.age()
		h.add(parentLog, customRow)
		h.full()
		check(h)
	})
	t.Run("upgrade before the route", func(t *testing.T) {
		h := start(t)
		h.ageMore()
		h.full()
		h.restart()
		h.add(parentLog, customRow)
		h.full()
		check(h)
	})
}

func TestSubagentWithoutItsParent(t *testing.T) {
	h := newClaudeHome(t)
	h.write(childLog, answerRow("c", 2))
	h.full()
	h.want("never seen", map[string]string{"c": "other"})
	if h.inferred() != 0 || len(h.found()) != 0 {
		t.Fatal("an orphan counts for the subscription", h.found())
	}
	h.write(parentLog, loginRow)
	h.full()
	h.want("found", map[string]string{"c": "default"})
	h.add(parentLog, customRow)
	h.full()
	h.want("changed", map[string]string{"c": "multiple"})
	h.remove(parentLog)
	h.add(childLog, answerRow("d", 3))
	h.restart()
	h.full()
	h.want("deleted", map[string]string{"c": "multiple", "d": "multiple"})
	// What the subagent was read with stands even without the state of its parent.
	h.exec("DELETE FROM streams WHERE file=?", h.file(parentLog).key)
	h.restart()
	h.add(childLog, answerRow("e", 4))
	if _, replace := h.replaced(childLog); replace {
		t.Fatal("read again without its parent")
	}
	h.full()
	h.want("forgotten", map[string]string{"c": "multiple", "d": "multiple", "e": "multiple"})
}

func TestSubagentUpgrade(t *testing.T) {
	for _, c := range []struct {
		name    string
		parent  []string
		gone    bool
		replace bool
		want    string
	}{
		{name: "login", parent: []string{loginRow}, want: "default"},
		{name: "parent without a route", want: "default"},
		{name: "custom endpoint", parent: []string{customRow}, replace: true, want: "custom-endpoint"},
		{name: "several routes", parent: []string{customRow, loginRow}, replace: true, want: "multiple"},
		{name: "parent is gone", parent: []string{loginRow}, gone: true, replace: true, want: "other"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newClaudeHome(t)
			h.write(parentLog, c.parent...)
			h.write(childLog, answerRow("c", 2))
			h.full()
			h.age()
			if c.gone {
				h.remove(parentLog)
			} else {
				h.hot(parentLog)
			}
			if again, replace := h.replaced(childLog); !again || replace != c.replace {
				t.Fatalf("the upgrade reads %t, all of it %t", again, replace)
			}
			h.full()
			h.want("upgraded", map[string]string{"c": c.want})
			if st := h.state(childLog); !st.ClaudeRouteRead || st.ClaudeInherited.Connection != c.want {
				t.Fatalf("%+v", st)
			}
			if again, _ := h.replaced(childLog); again {
				t.Fatal("the second pass reads the log again")
			}
			if c.gone { // only that the log was there once is left of it
				h.exec("DELETE FROM streams WHERE file=?", h.file(parentLog).key)
			}
			h.equalsFresh("upgraded")
		})
	}
}

const deepLog = "one/subagents/agent/subagents/deep"

// A subagent that starts another hands down what it was handed itself.
func TestSubagentOfASubagent(t *testing.T) {
	h := newClaudeHome(t)
	h.write(deepLog, answerRow("d", 3))
	h.write(childLog, answerRow("c", 2))
	h.write(parentLog, customRow)
	h.full()
	h.want("custom endpoint", map[string]string{"c": "custom-endpoint", "d": "custom-endpoint"})
	h.add(parentLog, loginRow)
	h.hot(parentLog)
	h.want("both", map[string]string{"c": "multiple", "d": "multiple"})
	h.hot(deepLog, childLog)
	h.equalsFresh("a chain")
}

func TestSubagentThatLeavesTheRouteOfItsParent(t *testing.T) {
	h := newClaudeHome(t)
	h.write(parentLog, customRow)
	h.write(childLog, answerRow("c", 2))
	h.write(deepLog, answerRow("d", 3))
	h.full()
	h.add(childLog, loginRow)
	h.hot(childLog)
	h.want("the login after an answer", map[string]string{"c": "custom-endpoint", "d": "multiple"})
	h.equalsFresh("the login after an answer")

	h = newClaudeHome(t)
	h.write(parentLog, customRow)
	h.write(childLog, loginRow, answerRow("c", 2))
	h.write(deepLog, answerRow("d", 3))
	h.full()
	h.want("the login from the start", map[string]string{"c": "default", "d": "default"})
}

// A long scan looks at the hot files in between. A parent that it has read
// already can have grown by then.
func TestHotFilesOfALongScan(t *testing.T) {
	for name, hot := range map[string][]string{"subagent alone": {childLog}, "both": {parentLog, childLog}, "parent alone": {parentLog}} {
		t.Run(name, func(t *testing.T) {
			h := newClaudeHome(t)
			h.write(parentLog, "\n")
			h.write(childLog, answerRow("c", 2))
			h.full()
			h.scan.hot = nil
			for _, v := range hot {
				h.scan.hot = append(h.scan.hot, h.file(v))
			}
			p := &updatePass{scanner: &h.scan, mode: scanFull, visited: map[string]bool{}}
			if err := p.readFile(t.Context(), h.file(childLog), scanHot, nil); err != nil || !p.visited[h.file(parentLog).key] {
				t.Fatal(p.visited, err)
			}
			h.add(parentLog, customRow)
			if err := p.refreshHotFiles(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := p.flush(t.Context()); err != nil {
				t.Fatal(err)
			}
			h.want("grown", map[string]string{"c": "custom-endpoint"})
			h.equalsFresh("grown")
		})
	}
}
