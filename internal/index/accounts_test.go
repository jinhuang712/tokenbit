package index

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestAttributionCoverageAndMidSessionSwitch(t *testing.T) {
	db := database(t)
	ctx := t.Context()
	a, b, c := event("a", 90, 70), event("b", 30, 0), event("c", 80, 20)
	a.Profile = "p"
	b.Profile = "p"
	c.Profile = "p2"
	b.At = instant.Add(time.Hour)
	c.Creator = "not_billing"
	events := []meter.Event{a, b, c}
	save(t, db, change{key: "file", events: events})
	old := read(t, db, Filter{})
	if old.Totals.Unattributed != 200 || *old.Totals.Attribution != 0 {
		t.Fatal(old.Totals)
	}
	rule := meter.Binding{Profile: "p", Client: a.Client, Connection: a.Connection, From: instant, Until: b.At, Target: "personal", Subscription: "claude", Kind: "included"}
	second := rule
	second.From = b.At
	second.Until = time.Time{}
	second.Target = "work"
	p := meter.Preferences{Bindings: []meter.Binding{rule, second}, Aliases: map[string]string{"personal": "个人", "work": "团队"}}
	if err := db.commit(ctx, nil, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	r := read(t, db, Filter{Group: "account", Session: a.Session})
	if r.Totals.Total != old.Totals.Total || r.Totals.Attributed != 120 || r.Totals.Unattributed != 80 || *r.Totals.Attribution != .6 || len(r.Groups) != 3 || len(r.Events) != 3 {
		t.Fatal(r)
	}
	per := read(t, db, Filter{Account: "work", Session: a.Session})
	if per.Totals.Total != 30 || len(per.Events) != 1 || per.Events[0].Account != "work" || per.Events[0].AccountBasis != "profile_binding" || per.Aliases["work"] != "团队" {
		t.Fatal(per)
	}
	if got := read(t, db, Filter{Profile: "p2", Creator: "not_billing", Account: "unknown"}); got.Totals.Total != 80 {
		t.Fatal(got)
	}
	if got := read(t, db, Filter{AccountBasis: "profile_binding", Group: "profile"}); len(got.Groups) != 1 || got.Groups[0].Key != "p" || got.Totals.Total != 120 {
		t.Fatal(got)
	}
	if got := read(t, db, Filter{Account: "unseen"}); got.Totals.Attribution != nil {
		t.Fatal(got.Totals)
	}
}
func TestConflictingProfileCopies(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		db := database(t)
		e := event("same", 88, 8)
		e.Profile = "p"
		c := e
		c.Profile = "q"
		b := meter.Binding{Profile: e.Profile, Client: e.Client, Connection: e.Connection, From: instant, Target: "A", Kind: "included", Subscription: "claude"}
		q := b
		q.Profile = "q"
		q.Target = "B"
		prefs := meter.Preferences{Bindings: []meter.Binding{b, q}}
		apply := func() {
			changes := []change{{key: "a", replace: true, events: []meter.Event{e}}, {key: "b", replace: true, events: []meter.Event{c}}}
			if reverse {
				changes[0], changes[1] = changes[1], changes[0]
			}
			if err := db.commit(t.Context(), changes, Status{}, prefs, true); err != nil {
				t.Fatal(err)
			}
		}
		apply()
		r := read(t, db, Filter{Session: e.Session})
		scoped := read(t, db, Filter{Session: e.Session, Account: "unknown"})
		if len(scoped.Events) != 1 || len(scoped.Events[0].Evidence) != 0 || scoped.Totals.Ambiguous != 88 {
			t.Fatal("scoped evidence", scoped)
		}
		if len(r.Events) != 1 || r.Totals.Ambiguous != 88 || r.Totals.Unattributed != 88 || len(r.Events[0].Evidence) != 1 || r.Events[0].Profile != "multiple" {
			t.Fatal(r)
		}
		c.Account = "verified"
		apply()
		r = read(t, db, Filter{Session: e.Session, Account: "verified"})
		if len(r.Events) != 1 || len(r.Events[0].Evidence) != 1 || r.Events[0].Evidence[0].Account != "verified" || r.Events[0].RequestAccount != "verified" || r.Totals.Attributed != 88 {
			t.Fatal(r)
		}
		e.Account = "other"
		apply()
		r = read(t, db, Filter{Session: e.Session})
		if len(r.Events) != 1 || r.Totals.Ambiguous != 88 || r.Events[0].RequestAccount != "" || r.Events[0].Account != "unknown" {
			t.Fatal(r)
		}
		save(t, db, change{key: "b", replace: true})
		if a := read(t, db, Filter{Account: "other"}); a.Totals.Total != 88 {
			t.Fatal(a)
		}
	}
}
func TestSeparateAccountQuotas(t *testing.T) {
	db := database(t)
	now := time.Now().UTC()
	a, b := 30.0, 90.0
	w := meter.Sample{Client: "codex", Account: "A", Pool: "codex", Minutes: 300, Reset: now.Add(time.Hour), Used: &a, AsOf: now, Fixed: true, Subscription: "chatgpt"}
	other := w
	other.Account = "B"
	other.Used = &b
	copy := w
	copy.Profile = "other"
	save(t, db, change{key: "test", windows: []meter.Sample{w, other}}, change{key: "second", windows: []meter.Sample{copy}})
	r, err := db.Query(t.Context(), Request{Command: "windows"})
	if err != nil || len(r.Windows) != 2 {
		t.Fatal(err, r.Windows)
	}
	selected, err := db.Query(t.Context(), Request{Command: "windows", Filter: Filter{Profile: "other", Client: "codex", Subscription: "chatgpt"}})
	if err != nil || len(selected.Windows) != 1 || selected.Windows[0].Profile != "other" || selected.Windows[0].Account != "A" {
		t.Fatal(selected.Windows, err)
	}
	if ok, err := db.Claim(t.Context(), r.Windows[0], "manual"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	x, err := db.Query(t.Context(), Request{Filter: Filter{Account: "A"}, Command: "windows"})
	if err != nil || len(x.Windows) != 1 || x.Windows[0].Muted || x.Windows[0].Remaining == nil || *x.Windows[0].Remaining != 70 {
		t.Fatal(x.Windows, err)
	}
}
func TestOneCodexFileCannotReassignResponse(t *testing.T) {
	db := database(t)
	original := event("r:one", 120, 12)
	original.Client = "codex"
	original.Basis = "response"
	original.Account = "first"
	later := original
	later.Account = ""
	later.At = original.At.Add(time.Hour)
	save(t, db, change{key: "rollout", events: []meter.Event{original, later}})
	r := read(t, db, Filter{Session: "s"})
	if r.Totals.Total != 120 || r.Events[0].Account != "first" || !r.Events[0].At.Equal(original.At) {
		t.Fatal(r)
	}
	later.Account = "second"
	save(t, db, change{key: "rollout", events: []meter.Event{later}})
	save(t, db, change{key: "rollout", events: []meter.Event{original}})
	r = read(t, db, Filter{Session: "s"})
	if len(r.Events) != 1 || r.Totals.Total != 120 || r.Totals.Ambiguous != 120 || !r.Events[0].AccountConflict {
		t.Fatal(r.Events)
	}
}
func TestPerAccountWeeklyAndSourceSeparation(t *testing.T) {
	db := database(t)
	a, b := event("a", 60, 30), event("b", 300, 0)
	a.Account = "A"
	b.Account = "B"
	a.Profile = "primary"
	b.Profile = "work"
	prior := a
	prior.ID = "prior"
	prior.At = instant.AddDate(0, 0, -7)
	p := meter.Preferences{Payments: []meter.Payment{
		{Account: "A", Kind: "subscription", At: instant, Cents: 1000, Subscription: "claude"},
		{Account: "B", Kind: "subscription", At: instant, Cents: 2000, Subscription: "claude"},
		{Kind: "extra", At: instant, Cents: 100, Subscription: "claude"},
	}}
	if err := db.commit(t.Context(), []change{{key: "d", events: []meter.Event{a, b, prior}}}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	until := instant.Add(time.Minute)
	q := Request{Command: "report", Desktop: true, Filter: Filter{Account: "A", From: &instant, Until: &until}}
	r, err := db.Query(t.Context(), q)
	if err != nil || r.Totals.Total != 60 || r.Weekly.Baseline.Total != 60 || *r.Paid != 10 || r.Extra != nil || len(r.Weekly.Models) != 1 || *r.Weekly.Models[0].Tokens.Before != 60 {
		t.Fatal(err, r)
	}
	q.Command = "usage"
	q.Group = "session"
	q.Session = "s"
	r, err = db.Query(t.Context(), q)
	if err != nil || len(r.Events) != 1 || r.Events[0].Account != "A" || r.Sessions[0].Profile != "primary" {
		t.Fatal(err, r)
	}
}
func TestDirectPlanBeatsGuessesAcrossCopies(t *testing.T) {
	db := database(t)
	a := event("shared", 15, 10)
	a.Profile = "direct"
	a.Account = "bill"
	b := a
	b.Profile = "guessed"
	b.Account = ""
	p := meter.Preferences{Bindings: []meter.Binding{
		{Client: a.Client, Connection: a.Connection, Profile: "direct", RequestAccount: "bill", Target: "bill", From: instant, Subscription: "correct", Kind: "included"},
		{Client: a.Client, Connection: a.Connection, Profile: "guessed", Target: "other", From: instant, Subscription: "legacy", Kind: "extra"},
	}}
	if err := db.commit(t.Context(), []change{{key: "a", events: []meter.Event{b}}, {key: "z", events: []meter.Event{a}}}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	r := read(t, db, Filter{Session: "s"})
	if len(r.Events) != 1 || r.Events[0].Account != "bill" || r.Events[0].Subscription != "correct" || r.Events[0].Kind != "included" || r.Totals.Attributed != 15 {
		t.Fatal(r.Events)
	}
}

// Construct a v2 index without using a previous binary or the original logs.
// The former account column was copied from the Codex session header.
func TestImportV2RetainsHistoryWithoutInventingAccount(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "usage-v2.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`
 CREATE TABLE streams(file,client,session,state,diagnostics);
 INSERT INTO streams VALUES('old','codex','s','{}',NULL);
 CREATE TABLE links(file,id,uuid);
 CREATE TABLE metadata(key,value);
 CREATE TABLE windows(file,scope,stamp,sample);
 CREATE TABLE muted(key,reason,expires);
 CREATE TABLE observation(id,revision,checked,status,settings);
 INSERT INTO observation VALUES(1,4,1770000000000,'{}','{}');
 CREATE TABLE facts(file,id,session,stamp,revised,client,provider,connection,account,project,model,version,
 input,cached,written,output,reasoning,total,comparable,measured,subscription,kind,binding,nano,price,mirror,raw);
 INSERT INTO facts VALUES('old','r:1','s',1770000000000,1770000000000,'codex','openai','openai','creator-id','p','m','v',
 4,0,0,2,0,6,1,1,'chatgpt','included','local_binding',NULL,'unpriced_model','',
 '{"account":"creator-id","id":"r:1","session":"s","client":"codex","input_tokens":4,"output_tokens":2,"total_tokens":6,"at":"2026-02-02T02:40:00Z"}');`)
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		db, err := Open(dir, true)
		if err != nil {
			t.Fatal(err)
		}
		r := read(t, db, Filter{Session: "s"})
		if r.Totals.Total != 6 || r.Totals.Attributed != 0 || r.Revision != 5 || len(r.Events) != 1 ||
			r.Events[0].Account != "unknown" || r.Events[0].Creator != "creator-id" || r.Events[0].Subscription != "chatgpt" {
			t.Fatal(r)
		}
		var raw string
		if err = db.db.QueryRow("SELECT raw FROM facts").Scan(&raw); err != nil || strings.Contains(raw, "\"account\"") {
			t.Fatal(err, raw)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
