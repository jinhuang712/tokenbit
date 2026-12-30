package adapter

import (
	"errors"
	"path/filepath"
	"testing"
)

// The starter has to work as it is, for an ID that is hard on every file of it.
func TestTheStarterBuildsAndPasses(t *testing.T) {
	const id = "9node_go-x"
	dir := filepath.Join(t.TempDir(), "starter")
	files, err := Scaffold(dir, id)
	if err != nil || len(files) != 4 {
		t.Fatal(files, err)
	}
	if _, err := Scaffold(dir, id); !errors.Is(err, ErrScaffold) {
		t.Fatal("it overwrites what is there:", err)
	}
	if _, err := Scaffold(t.TempDir(), "a/b"); !errors.Is(err, ErrManifest) {
		t.Fatal(err)
	}
	if early := Check(t.Context(), dir); early.OK || early.Steps[len(early.Steps)-1].Code != "adapter_binary_unavailable" {
		t.Fatalf("%+v", early)
	}
	goTool(t, dir, "vet", ".")
	goTool(t, dir, "build", "-o", program(dir), ".")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	empty := Check(t.Context(), dir)
	if !empty.OK || empty.Discovered.Profiles != 0 || !empty.Steps[len(empty.Steps)-1].Skipped {
		t.Fatalf("%+v", empty)
	}
	write(t, filepath.Join(home, "."+id, "usage.jsonl"), `{"id":"req-1","session":"s1","project":"/work/app","time":"2026-01-02T03:04:05Z","model":"model-1","input":1200,"output":80,"cache_read":1000}
odd
{"id":"req-2","time":"2026-01-02T03:05:05Z","input":5,"output":1}
{"id":"req-3","time":"2026-01`, 0o600)
	full := Check(t.Context(), dir)
	if !full.OK || full.Discovered.Offers != 1 || full.Usage[0].Events != 2 || full.Usage[0].Gaps["unreadable_line"] != 1 || !full.Usage[0].Complete {
		t.Fatalf("%+v", full)
	}
	reg, err := pin(dir, Linked)
	if err != nil {
		t.Fatal(err)
	}
	quota, err := NewExecAdapter(reg).ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: extID(id, "plan"), Client: extID(id, "app"), Profile: "default", Account: NewSanitizer(reg.Manifest).unnamed(extID(id, "app"), "default")}})
	if err != nil || quota.Code != "missing_key" {
		t.Fatal(quota, err)
	}
}
