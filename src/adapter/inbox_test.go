package adapter

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func TestWhatLayInTheInboxIsCheckedAgain(t *testing.T) {
	s := NewSanitizer(acmeManifest())
	cleaned := func() SourceUsage {
		r := usageOf(anEvent())
		r.Rejections = []meter.LimitRejection{{Session: private, AsOf: at}}
		r.Observations = []meter.Observation{aReading(func(*meter.Observation) {})}
		got, err := s.Usage(forApp, r)
		if err != nil {
			t.Fatal(err)
		}
		return SourceUsage{Client: forApp.Client, Profile: forApp.Profile, Result: got}
	}
	if got, err := s.Verify(cleaned()); err != nil || len(got.Result.Observations) != 1 || len(got.Result.Gaps) != 0 {
		t.Fatal(got, err)
	}
	// The clock may have been set back since. That costs one reading.
	early := cleaned()
	early.Result.Observations[0].AsOf = time.Now().Add(24 * time.Hour)
	if got, err := s.Verify(early); err != nil || len(got.Result.Events) != 1 || len(got.Result.Observations) != 0 || got.Result.Gaps[gapFuture] != 1 {
		t.Fatal(got, err)
	}
	for name, change := range map[string]func(*SourceUsage){
		"another client":           func(u *SourceUsage) { u.Client = "claude" },
		"an ID of somebody else":   func(u *SourceUsage) { u.Result.Events[0].ID = "msg_1" },
		"an ID of another profile": func(u *SourceUsage) { u.Result.Events[0].ID = "ext:acme:app:home:req-1" },
		"an ID of another client":  func(u *SourceUsage) { u.Result.Events[0].ID = "ext:acme:codex:work:req-1" },
		"a path for a model":       func(u *SourceUsage) { u.Result.Events[0].Model = "C:/Users/me/.ssh/id_rsa" },
		"a path for a connection":  func(u *SourceUsage) { u.Result.Events[0].Connection = "Users/me/key" },
		"a path for a provider":    func(u *SourceUsage) { u.Result.Events[0].Provider = "home/me" },
		"a path for a version":     func(u *SourceUsage) { u.Result.Events[0].Version = "C:/Users/me/v" },
		"a path for a period":      func(u *SourceUsage) { u.Result.Rejections[0].Period = "Users/me" },
		"a path for a pool":        func(u *SourceUsage) { u.Result.Observations[0].Pool = "Users/me" },
		"an event of a client":     func(u *SourceUsage) { u.Result.Events[0].Client = "claude" },
		"a folder":                 func(u *SourceUsage) { u.Result.Events[0].Project = "/Users/me" },
		"a session as it is":       func(u *SourceUsage) { u.Result.Events[0].Session = "me" },
		"a link to another":        func(u *SourceUsage) { u.Result.Events[0].MirrorIDs = []string{"x"} },
		"figures that cannot be":   func(u *SourceUsage) { u.Result.Events[0].Total = 1 },
		"a refusal of a client":    func(u *SourceUsage) { u.Result.Rejections[0].Client = "claude" },
		"a reading of Tokenbit's":  func(u *SourceUsage) { u.Result.Observations[0].Adapter = "" },
		"the account of a reading": func(u *SourceUsage) { u.Result.Observations[0].Account = "me" },
		"a snapshot":               func(u *SourceUsage) { u.Result.Mode = ModeSnapshot },
	} {
		u := cleaned()
		change(&u)
		if _, err := s.Verify(u); !errors.Is(err, ErrResult) {
			t.Errorf("%s is accepted: %v", name, err)
		}
	}
}

func TestIngestSortsLinesByTheirProfile(t *testing.T) {
	event := func(id, more string) string {
		return `{"type":"usage","id":"` + id + `","at":"2026-01-02T03:04:05Z","input_tokens":1,"elapsed_ms":5,"to_first_ms":2` + more + "}\n"
	}
	reg := RegisteredAdapter{ID: "acme", Enabled: true, Manifest: acmeManifest()}
	got, err := DecodeIngest(reg, []byte(event("a", `,"client":"app"`)+event("b", `,"client":"app","profile":"me@example.com"`)+event("c", `,"client":"app","profile":"default"`)+usageEnd))
	if err != nil || len(got) != 2 || got[0].Profile != "default" || len(got[0].Result.Events) != 2 || !digest.MatchString(got[1].Profile) {
		t.Fatalf("%+v %v", got, err)
	}
	dir := t.TempDir()
	if err := errors.Join(QueueUsage(dir, "acme", got), QueueScan(dir, "")); err != nil {
		t.Fatal(err)
	}
	files, err := InboxFiles(dir)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	item, err := ReadInbox(dir, files[0])
	if err != nil || !item.IsUsage() || len(item.Usage) != 2 {
		t.Fatalf("%+v %v", item, err)
	}
	for _, u := range item.Usage {
		if _, err := NewSanitizer(acmeManifest()).Verify(u); err != nil || u.Result.Events[0].ElapsedMS != 5 || *u.Result.Events[0].ToFirstMS != 2 {
			t.Fatalf("%+v %v", u, err)
		}
	}
	if scan, err := ReadInbox(dir, files[1]); err != nil || scan.IsUsage() || scan.Adapter != "" {
		t.Fatal(scan, err)
	}
	for _, name := range files {
		if err := DropInbox(dir, name); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{
		"a client that nobody named": event("a", "") + usageEnd, "a built-in client": event("a", `,"client":"ext.claude.app"`) + usageEnd,
		"a snapshot": event("a", `,"client":"app"`) + `{"type":"done","mode":"snapshot","complete":true}`, "half of it": `{"type":"done","mode":"incremental"}`,
	} {
		if got, err := DecodeIngest(reg, []byte(data)); !errors.Is(err, ErrResult) || got != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheInboxTakesNothingOdd(t *testing.T) {
	dir := t.TempDir()
	inbox, err := OpenInbox(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"1.json": "{", "2.json": `{"version":2,"kind":"scan"}`, "3.json": `{"version":1,"kind":"run"}`, "4.json": `{"version":1,"kind":"usage"}`,
		"5.json": `{"version":1,"kind":"usage","adapter":"acme","sources":[{"client":"c","profile":"p","result":{"mode":"incremental","complete":true},"spans":[{"event":3}]}]}`,
	} {
		if err := os.WriteFile(filepath.Join(inbox, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadInbox(dir, name); !errors.Is(err, ErrInbox) {
			t.Error(name, err)
		}
	}
	for range maxInboxFiles - 5 {
		if err := QueueScan(dir, "acme"); err != nil {
			t.Fatal(err)
		}
	}
	if err := QueueScan(dir, "acme"); !errors.Is(err, ErrInboxFull) {
		t.Fatal("the inbox grows without end", err)
	}
}
