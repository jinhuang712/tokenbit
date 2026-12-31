package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

type answer map[string]any

// spoken is what a command said, and how it ended.
type spoken struct {
	args      []string
	code      int
	out, diag bytes.Buffer
}

// tell runs a command and wants one answer with this exit code.
func tell(t *testing.T, code int, args ...string) answer {
	t.Helper()
	s := &spoken{args: args}
	s.code = runQuery(t.Context(), args, &s.out, &s.diag)
	return s.answer(t, code)
}

func (s *spoken) answer(t *testing.T, code int) answer {
	t.Helper()
	var doc answer
	if err := json.Unmarshal(s.out.Bytes(), &doc); err != nil || s.code != code || doc["schema_version"] != float64(schemaVersion) {
		t.Fatalf("%v: exit code %d, want %d: %s %s", s.args, s.code, code, s.out.String(), s.diag.String())
	}
	return doc
}

func (a answer) at(path string) any {
	var v any = map[string]any(a)
	for part := range strings.SplitSeq(path, ".") {
		switch now := v.(type) {
		case map[string]any:
			v = now[part]
		case []any:
			first, ok := firstOf(now)
			if !ok {
				return nil
			}
			v = first[part]
		default:
			return nil
		}
	}
	return v
}

func firstOf(list []any) (map[string]any, bool) {
	if len(list) == 0 {
		return nil, false
	}
	first, ok := list[0].(map[string]any)
	return first, ok
}

// list is a part of the answer that has to be a list, perhaps an empty one.
func (a answer) list(t *testing.T, name string) []any {
	t.Helper()
	out, ok := a[name].([]any)
	if !ok {
		t.Fatalf("%s is no list in %v", name, a)
	}
	return out
}

func (a answer) want(t *testing.T, all map[string]any) {
	t.Helper()
	for path, want := range all {
		if got := a.at(path); got != want {
			t.Fatalf("%s is %v, want %v in %v", path, got, want, a)
		}
	}
}

func TestAdapterCommandsFromTheStarterToTheEnd(t *testing.T) {
	home, data, dir := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "mine")
	tell(t, exitOK, "adapter", "init", "mine", "--dir", dir).want(t, map[string]any{"adapter": "mine"})
	binary := filepath.Join(dir, "bin", "adapter")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.CommandContext(t.Context(), "go")
	build.Args = append(build.Args, "build", "-o", binary, ".")
	build.Dir, build.Env = dir, append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENBIT_DATA_DIR", data)
	if err := os.MkdirAll(filepath.Join(home, ".mine"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".mine", "usage.jsonl"), []byte(`{"id":"a","time":"2026-01-02T03:04:05Z","input":5,"output":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tell(t, exitOK, "adapter", "check", dir).want(t, map[string]any{"ok": true, "report.discovered.profiles": 1.0, "report.usage.events": 1.0, "report.isolation.level": adapter.IsolationLevel()})
	if none := tell(t, exitOK, "adapter").list(t, "adapters"); len(none) != 0 {
		t.Fatal("checking adds it", none)
	}
	tell(t, exitOK, "adapter", "add", "--link", dir).want(t, map[string]any{"adapter.enabled": false, "adapter.linked": true})
	tell(t, exitError, "adapter", "scan", "--adapter", "mine").want(t, map[string]any{"error": "adapter_disabled"})
	ingest(t, "").answer(t, exitError).want(t, map[string]any{"error": "adapter_disabled"})
	tell(t, exitOK, "adapter", "add", dir).want(t, map[string]any{"adapter.enabled": false, "adapter.linked": false})
	tell(t, exitOK, "adapter", "enable", "mine", "--json").want(t, map[string]any{"adapter.enabled": true, "online_quota_checks": false})
	tell(t, exitOK, "adapter", "list").want(t, map[string]any{"adapters.id": "mine", "adapters.enabled": true})
	tell(t, exitOK, "adapter", "scan").want(t, map[string]any{
		"ok": true, "queued": true, "scanned.profiles.client": "ext.mine.app", "scanned.subscriptions.subscription": "ext.mine.plan", "scanned.quota_offers.account": meter.Hash("ext:mine:unnamed_account:ext.mine.app:default"),
	})
	const line = `{"type":"usage","id":"b","client":"app","project_path":"/secret/place","at":"2026-01-02T03:04:05Z","input_tokens":5}` + "\n"
	ingest(t, line+`{"type":"done","mode":"incremental","complete":true}`).answer(t, exitOK).want(t, map[string]any{"status": "queued", "events": 1.0, "observations": 0.0})
	ingest(t, line).answer(t, exitError).want(t, map[string]any{"error": "invalid_protocol"})
	tell(t, exitOK, "adapter", "doctor").want(t, map[string]any{"indexed": false, "inbox_pending": 2.0, "adapters.digest": "ok"})
	if files, err := adapter.InboxFiles(data); err != nil || len(files) != 2 {
		t.Fatal(files, err)
	} else if text := fileOf(t, filepath.Join(data, adapter.InboxDir, files[1])); bytes.Contains(text, []byte("secret")) {
		t.Fatal("the inbox names a folder", string(text))
	}
	checkDoctorAndRemoval(t, data)
}

func checkDoctorAndRemoval(t *testing.T, data string) {
	t.Helper()
	t.Setenv("TOKENBIT_DATA_DIR", data)
	reg, err := adapter.FindAdapter(data, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reg.Dir, adapter.ManifestFile), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	tell(t, exitOK, "adapter", "doctor", "mine").want(t, map[string]any{"adapters.digest": "digest_mismatch"})
	tell(t, exitError, "adapter", "scan").want(t, map[string]any{"ok": false, "scanned.error": "digest_mismatch"})
	tell(t, exitError, "adapter", "enable", "mine").want(t, map[string]any{"error": "digest_mismatch"})
	tell(t, exitOK, "adapter", "disable", "mine").want(t, map[string]any{"adapter.enabled": false})
	tell(t, exitOK, "adapter", "remove", "mine").want(t, map[string]any{"removed": "mine", "deleted_copy": true})
	tell(t, exitError, "adapter", "remove", "mine").want(t, map[string]any{"error": "unknown_adapter"})
	tell(t, exitError, "adapter", "doctor", "mine").want(t, map[string]any{"error": "unknown_adapter"})
}

func TestAdapterCommandsNameWhatIsWrong(t *testing.T) {
	t.Setenv("TOKENBIT_DATA_DIR", t.TempDir())
	for line, want := range map[string]string{
		"adapter drop": "use init", "adapter enable": "the form is: tokenbit adapter enable ID", "adapter enable a b": "the form is", "adapter list x": "the form is",
		"adapter enable A.B": "an adapter ID", "adapter scan --adapter A.B": "an adapter ID", "adapter add x --copy": "unknown flag", "adapter list --link": "unknown flag",
		"adapter list --json=false": "--json=false", "ingest": "--adapter is", "ingest --adapter /etc": "--adapter is",
	} {
		doc := tell(t, exitInvalidArg, strings.Fields(line)...)
		if message, _ := doc["message"].(string); doc["error"] != "invalid_arguments" || !strings.Contains(message, want) {
			t.Errorf("%s: %v", line, doc)
		}
	}
	folder := t.TempDir()
	doc := tell(t, exitError, "adapter", "add", filepath.Join(folder, "secret"))
	if message, _ := doc["message"].(string); doc["error"] != "invalid_manifest" || message == "" || strings.Contains(message, "secret") {
		t.Fatal(doc)
	}
	tell(t, exitError, "adapter", "check", folder).want(t, map[string]any{"ok": false, "report.steps.code": "invalid_manifest"})
}

// An empty argument is most often a variable that nobody set. It must not mean
// this folder, or all adapters.
func TestAnEmptyArgumentIsNoArgument(t *testing.T) {
	t.Setenv("TOKENBIT_DATA_DIR", t.TempDir())
	for _, args := range [][]string{
		{"adapter", "add", ""}, {"adapter", "add", "", "--link"}, {"adapter", "check", ""}, {"adapter", "doctor", ""}, {"adapter", "remove", ""}, {"adapter", "list", ""},
		{"adapter", "scan", "--adapter", ""}, {"adapter", "scan", "--adapter="}, {"adapter", "init", "mine", "--dir", ""}, {"ingest", "--adapter", ""},
	} {
		if doc := tell(t, exitInvalidArg, args...); doc["error"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, doc)
		}
	}
}

// anAdapter registers an adapter whose program is never started here.
func anAdapter(t *testing.T, data, id string) {
	t.Helper()
	dir := t.TempDir()
	program := "adapter"
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	manifest := `{"protocol":1,"id":"` + id + `","version":"1","name":{"en":"A"},"entrypoint":["adapter"],"capabilities":["usage"],"usage_modes":["incremental"],"clients":[{"id":"app","name":{"en":"A"}}]}`
	setFile(t, filepath.Join(dir, adapter.ManifestFile), []byte(manifest), 0o600)
	setFile(t, filepath.Join(dir, program), []byte("none"), 0o700)
	if _, err := adapter.AddAdapter(data, dir, adapter.Copied); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.EnableAdapter(data, id); err != nil {
		t.Fatal(err)
	}
}

// synthAdapter builds the adapter of a tool that does not exist, and gives it a
// home with a quota of every kind.
func synthAdapter(t *testing.T) (bundle string) {
	t.Helper()
	bundle = t.TempDir()
	name := filepath.Join(bundle, "bin", "adapter")
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	build := exec.CommandContext(t.Context(), "go")
	build.Args = append(build.Args, "build", "-o", name, "../index/testdata/synth")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	setFile(t, filepath.Join(bundle, adapter.ManifestFile), fileOf(t, "../index/testdata/synth/manifest.json"), 0o600)
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".synth"), 0o700); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{"ide.jsonl": "", "cli.jsonl": "", "quota": "all"} {
		setFile(t, filepath.Join(home, ".synth", file), []byte(text), 0o600)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SYNTH_API_KEY", "secret-key-value")
	return bundle
}

// onScreen is an offer as the desktop shows it, with what only that knows.
func onScreen(t *testing.T, db *index.Store, src quota.Source) index.QuotaOfferView {
	t.Helper()
	r, err := db.Query(t.Context(), index.Request{Command: "discover", Desktop: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, offer := range r.QuotaOffers {
		if offer.Source() == src {
			return offer
		}
	}
	t.Fatal("nobody offers", src)
	return index.QuotaOfferView{}
}

// watchAdapters does what the desktop does with adapters while it runs.
func watchAdapters(t *testing.T, data string) *index.Store {
	t.Helper()
	db, err := index.Open(data, true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 2)
	go func() { ended <- db.RunAdapters(ctx, nil, nil) }()
	go func() { ended <- db.ObserveQuota(ctx, nil, nil, nil, nil) }()
	t.Cleanup(func() {
		stop()
		for _, err := range []error{<-ended, <-ended} {
			if !errors.Is(err, context.Canceled) {
				t.Error("a loop ended by itself:", err)
			}
		}
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

// comes repeats a command until its answer is as it should be.
func comes(t *testing.T, ok func(answer) bool, args ...string) answer {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		doc := tell(t, exitOK, args...)
		if ok(doc) {
			return doc
		}
		if time.Now().After(deadline) {
			t.Fatalf("%v never comes to it: %v", args, doc)
		}
	}
}

func TestTheQuotasOfAnAdapterInTheAnswers(t *testing.T) {
	bundle, data := synthAdapter(t), buildIndexedTestDir(t)
	t.Setenv("TOKENBIT_DATA_DIR", data)
	for _, command := range []string{"windows", "discover"} {
		doc := tell(t, exitOK, command)
		if _, ok := doc["observations"]; ok || doc["quota_offers"] != nil {
			t.Fatalf("%s names what is not there: %v", command, doc)
		}
	}
	tell(t, exitOK, "adapter", "add", bundle)
	tell(t, exitOK, "adapter", "enable", "synth").want(t, map[string]any{"online_quota_checks": false})
	db := watchAdapters(t, data)
	doc := comes(t, func(a answer) bool { return a.at("quota_offers.available") == true && a["observations"] != nil }, "discover")
	doc.want(t, map[string]any{
		"quota_offers.adapter": "synth", "quota_offers.client": "ext.synth.ide", "quota_offers.subscription": "ext.synth.pro",
		"quota_offers.local_only": false, "quota_offers.enabled": false, "quota_offers.blocked_reason": nil,
	})
	text := func(path string) string {
		out, ok := doc.at(path).(string)
		if !ok || out == "" {
			t.Fatal("no", path)
		}
		return out
	}
	if doc["quota_refresh"] != nil {
		t.Fatal("an offer is a check that is on", doc["quota_refresh"])
	}
	offer := index.QuotaOfferView{Adapter: "synth", Client: "ext.synth.ide", Subscription: "ext.synth.pro", Profile: text("quota_offers.profile"), Account: text("quota_offers.account")}
	db.SwitchQuota(onScreen(t, db, offer.Source()).TurnOn())
	doc = comes(t, func(a answer) bool { return a.at("quota_refresh.status") == "ok" }, "discover")
	doc.want(t, map[string]any{"quota_offers.enabled": true, "quota_refresh.adapter": "synth", "quota_refresh.subscription": "ext.synth.pro"})
	wantReadings(t, offer.Account)
	tell(t, exitOK, "adapter", "disable", "synth")
	doc = tell(t, exitOK, "discover")
	doc.want(t, map[string]any{"quota_offers.available": false, "quota_offers.enabled": false, "quota_offers.blocked_reason": "adapter_disabled"})
	if printed, err := json.Marshal(doc); err != nil || bytes.Contains(printed, []byte("secret")) {
		t.Fatal("the answer names a person, a folder or a key", err)
	}
}

// The synthetic adapter does not say who is signed in to two of its profiles. Each
// of them has a quota of its own.
func TestBothProfilesWithoutANameInTheAnswers(t *testing.T) {
	bundle, data := synthAdapter(t), buildIndexedTestDir(t)
	setFile(t, filepath.Join(os.Getenv("HOME"), ".synth", "quota"), []byte("unnamed"), 0o600)
	t.Setenv("TOKENBIT_DATA_DIR", data)
	tell(t, exitOK, "adapter", "add", bundle)
	tell(t, exitOK, "adapter", "enable", "synth")
	watchAdapters(t, data)
	left := func(args ...string) map[string]any {
		of := map[string]any{}
		windows, _ := tell(t, exitOK, append([]string{"windows", "--subscription", "ext.synth.pro"}, args...)...)["windows"].([]any)
		for _, one := range windows {
			w := answer(one.(map[string]any)) //nolint:forcetypeassert // it fails the test all the same
			if w.at("stale") != false {
				t.Fatal("it is old", w)
			}
			of[w.at("profile").(string)+" "+w.at("account").(string)] = w.at("remaining_percent") //nolint:forcetypeassert // as above
		}
		return of
	}
	account := func(profile string) string { return meter.Hash("ext:synth:unnamed_account:ext.synth.ide:" + profile) }
	home, work := "home "+account("home"), "work "+account("work")
	comes(t, func(answer) bool { all := left(); return all[home] != nil && all[work] != nil }, "windows")
	if all := left(); all[home] != 60.0 || all[work] != 55.0 {
		t.Fatal(all)
	}
	if one := left("--account", account("work")); len(one) != 1 || one[work] != 55.0 {
		t.Fatal(one)
	}
	if one := left("--profile", "home"); len(one) != 1 || one[home] != 60.0 {
		t.Fatal(one)
	}
}

// wantReadings checks what windows has of each kind, and that its filters hold
// for them too.
func wantReadings(t *testing.T, account string) {
	t.Helper()
	of := map[string]answer{}
	doc := tell(t, exitOK, "windows", "--subscription", "ext.synth.pro", "--client", "ext.synth.ide", "--account", account)
	doc.want(t, map[string]any{"windows.origin": "adapter:synth", "windows.remaining_percent": 50.0})
	for _, one := range doc.list(t, "observations") {
		if o, ok := one.(map[string]any); ok && o["origin"] == "adapter:synth" {
			of[answer(o).at("kind").(string)] = o //nolint:forcetypeassert // it fails the test all the same
		}
	}
	for kind, want := range map[string]map[string]any{
		"balance":   {"currency": "CNY", "remaining_amount": 86.5, "total_amount": 100.0, "stale": false, "resets_at": nil},
		"budget":    {"currency": "USD", "used_amount": 42.0, "limit_amount": 60.0, "used_percent": 70.0, "stale": false},
		"inventory": {"available": 2.0, "reset_type": "weekly", "stale": false, "currency": nil},
	} {
		of[kind].want(t, want)
		if of[kind]["as_of"] == nil {
			t.Error("nobody learns when it was read:", kind)
		}
	}
	if of["budget"]["resets_at"] == nil || len(of["inventory"].list(t, "expiries")) != 1 {
		t.Fatal(of)
	}
	for _, other := range [][]string{{"--subscription", "claude"}, {"--client", "opencode"}, {"--account", "somebody"}} {
		if doc := tell(t, exitOK, append([]string{"windows"}, other...)...); doc["observations"] != nil {
			t.Errorf("%v shows %v", other, doc["observations"])
		}
	}
}

func TestAdapterHelpNamesEveryFlag(t *testing.T) {
	flags := map[string]bool{}
	for name := range adapterActions() {
		if !strings.Contains(settingDocs[adapterCommand].actions, name) {
			t.Error("the help leaves out", name)
		}
		fs := flag.NewFlagSet(name, flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		bindAdapterFlags(fs, name, &adapterFlags{})
		fs.VisitAll(func(f *flag.Flag) { flags[f.Name] = true })
	}
	doc := settingDocs[adapterCommand].flags
	for name := range flags {
		if doc[name] == "" {
			t.Error("no help for --" + name)
		}
	}
	if len(doc) != len(flags) {
		t.Error("the help names a flag that nobody has", doc)
	}
	for _, args := range [][]string{{"adapter", "--help"}, {"help", "adapter"}, {"adapter", "add", "-h"}, {"ingest", "--help"}} {
		if doc := runHelpCase(t, args); doc["forms"] == nil || doc["read_only"] != false {
			t.Error(args, doc)
		}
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

func setFile(t *testing.T, name string, data []byte, perm os.FileMode) {
	t.Helper()
	root, base := inFolder(t, name)
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(base, data, perm); err != nil {
		t.Fatal(err)
	}
}
