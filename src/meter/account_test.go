package meter

import (
	"testing"
	"time"
)

func TestAccountRules(t *testing.T) {
	at := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
	base := Binding{Client: "codex", Connection: "openai", Profile: "one", From: at.Add(-time.Hour), Target: "personal", Subscription: "chatgpt", Kind: "included"}
	e := Event{Client: base.Client, Connection: base.Connection, Profile: "one", Creator: "creator", Session: "s", At: at}
	legacy := base
	legacy.Target = ""
	legacy.Profile = ""
	legacy.Account = "creator"
	p := Preferences{Bindings: []Binding{legacy}}
	if a := p.Resolve(e); a.Account != Unknown || a.AccountBasis != "creator_only" || a.Subscription != "chatgpt" {
		t.Fatal("legacy promoted", a)
	}
	e.ExtraProfile = true
	if a := p.Resolve(e); a.Subscription != Unknown {
		t.Fatal("legacy applied to new profile", a)
	}
	p.Bindings = append(p.Bindings, base)
	if a := p.Resolve(e); a.Account != "personal" {
		t.Fatal(a)
	}
	e.Account = "direct"
	if a := p.Resolve(e); a.Account != "direct" || a.Subscription != Unknown {
		t.Fatal(a)
	}
	e.Account = ""
	next := base
	next.Session = e.Session
	next.Target = "work"
	next.From = at
	third := next
	third.Target = "conflict"
	p.Bindings = append(p.Bindings, next)
	if a := p.Resolve(e); a.Account != "work" || a.AccountBasis != "session_binding" {
		t.Fatal(a)
	}
	e.At = at.Add(-time.Nanosecond)
	if a := p.Resolve(e); a.Account != "personal" {
		t.Fatal(a)
	}
	e.At = at
	p.Bindings = append(p.Bindings, third)
	if a := p.Resolve(e); a.Account != Unknown || a.AccountBasis != "conflicting_bindings" {
		t.Fatal(a)
	}
	e.Profile = "another"
	if a := p.Resolve(e); a.Account != Unknown {
		t.Fatal(a)
	}
}
func TestAccountIntervalsAndAlias(t *testing.T) {
	dir := t.TempDir()
	_, err := ReadPreferences(dir)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := Binding{Client: "claude", Connection: "default", Target: "c1", Kind: "included", Subscription: "claude", Profile: "work", From: at}
	if err = SaveBinding(dir, b, "个人"); err != nil {
		t.Fatal(err)
	}
	b.Target = "c2"
	b.From = at.Add(time.Hour)
	b.Until = at.Add(2 * time.Hour)
	if err = SaveBinding(dir, b, "团队"); err != nil {
		t.Fatal(err)
	}
	p, err := ReadPreferences(dir)
	if err != nil || len(p.Bindings) != 3 || p.Aliases["c2"] != "团队" {
		t.Fatal(p, err)
	}
	for i, want := range []string{"c1", "c2", "c1"} {
		got := p.Resolve(Event{Client: b.Client, Connection: b.Connection, Profile: "work", At: at.Add(time.Hour * time.Duration(i))})
		if got.Account != want {
			t.Errorf("interval %d: %+v", i, got)
		}
	}
}
func TestDirectAccountCannotInheritLegacyPlan(t *testing.T) {
	t0 := time.Now()
	b := Binding{Client: "codex", Connection: "openai", From: t0, Kind: "included", Subscription: "personal"}
	verified := Event{Client: "codex", Connection: "openai", Creator: "created", Account: "bill", Profile: "P", At: t0}
	p := Preferences{Bindings: []Binding{b}}
	if a := p.Resolve(verified); a.Account != "bill" || a.Subscription != Unknown || a.Kind != Unknown {
		t.Fatal(a)
	}
	b.Profile = "P"
	b.Target = "bill"
	p.Bindings = append(p.Bindings, b)
	if a := p.Resolve(verified); a.Account != "bill" || a.Subscription != "personal" {
		t.Fatal(a)
	}
}
func TestRenameIsDisplayOnly(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadPreferences(dir); err != nil {
		t.Fatal(err)
	}
	if err := RenameAccount(dir, "creator", "我的账号"); err != nil {
		t.Fatal(err)
	}
	p, err := ReadPreferences(dir)
	if err != nil || p.Aliases["creator"] != "我的账号" || len(p.Bindings) != 0 {
		t.Fatal(p, err)
	}
	if a := p.Resolve(Event{Creator: "creator"}); a.Account != Unknown {
		t.Fatal(a)
	}
	if err := RenameAccount(dir, "creator", ""); err != nil {
		t.Fatal(err)
	}
	p, err = ReadPreferences(dir)
	if err != nil || len(p.Aliases) != 0 {
		t.Fatal(p, err)
	}
}
