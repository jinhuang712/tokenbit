package index

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// extWorld is a computer with the tool that the synthetic adapter reads, the
// adapter itself, compiled from its source, and one log of Claude Code.
type extWorld struct {
	t      *testing.T
	db     *Store
	home   string // of the user
	bundle string // the adapter as its author hands it out
}

// synthProgram compiles the synthetic adapter once for all tests.
var synthProgram = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "tokenbit-synth-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	out := filepath.Join(dir, "synth")
	cmd := exec.CommandContext(context.Background(), "go")
	cmd.Args = append(cmd.Args, "build", "-o", out, "./testdata/synth")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=")
	if text, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("go build: %w: %s", err, text)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile("synth")
})

func binaryName(dir string) string {
	name := filepath.Join(dir, "bin", "adapter")
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func newExtWorld(t *testing.T) *extWorld {
	t.Helper()
	w := &extWorld{t: t, home: t.TempDir(), bundle: t.TempDir()}
	built, err := synthProgram()
	name := binaryName(w.bundle)
	if err = errors.Join(err, os.Mkdir(filepath.Dir(name), 0o700)); err != nil {
		t.Fatal(err)
	}
	program(t, name, built)
	writeProfileFixture(t, filepath.Join(w.bundle, "manifest.json"), string(fileOf(t, "testdata/synth/manifest.json")))
	t.Setenv("HOME", w.home)
	t.Setenv("USERPROFILE", w.home)
	t.Setenv("SYNTH_API_KEY", "secret-key-value")
	w.db = database(t)
	w.log("ide", 100, 10, 200, 20, 300, 30)
	w.log("cli", 1000, 1, 2000, 2)
	w.scanBuiltIn()
	return w
}

// log writes the requests of a client: input and output tokens of each.
func (w *extWorld) log(client string, tokens ...int64) {
	w.t.Helper()
	var text strings.Builder
	n := 0
	for pair := range slices.Chunk(tokens, 2) {
		if len(pair) != 2 {
			w.t.Fatal("a request without its output")
		}
		fmt.Fprintf(&text, `{"ID":"%s-%d","Input":%d,"Output":%d,"At":%q}`+"\n", client, n, pair[0], pair[1], time.Now().UTC().Add(-time.Hour).Format(time.RFC3339))
		n++
	}
	writeProfileFixture(w.t, filepath.Join(w.home, ".synth", client+".jsonl"), text.String())
}

func (w *extWorld) fault(kind string) {
	w.t.Helper()
	writeProfileFixture(w.t, filepath.Join(w.home, ".synth", "fault"), kind)
}

// scanBuiltIn has the usual observer read the log of Claude Code.
func (w *extWorld) scanBuiltIn() {
	w.t.Helper()
	writeProfileFixture(w.t, filepath.Join(w.home, "claude", "one.jsonl"), claudeLog(time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), 70))
	ctx, stop := context.WithTimeout(w.t.Context(), 20*time.Second)
	defer stop()
	ready := make(chan struct{})
	go func() {
		<-ready
		stop()
	}()
	if err := w.db.Observe(ctx, []Root{{"claude", filepath.Join(w.home, "claude")}}, ready, nil, nil); !errors.Is(err, context.Canceled) {
		w.t.Fatal(err)
	}
}

func (w *extWorld) install() adapter.RegisteredAdapter {
	w.t.Helper()
	reg, err := adapter.AddAdapter(w.db.dir, w.bundle, adapter.Copied)
	if err != nil || reg.Enabled {
		w.t.Fatal(reg.Enabled, err)
	}
	if reg, err = adapter.EnableAdapter(w.db.dir, reg.ID); err != nil || !reg.Enabled {
		w.t.Fatal(err)
	}
	return reg
}

func (w *extWorld) sync() {
	w.t.Helper()
	if err := w.db.SyncAdaptersOnce(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *extWorld) query(q Request) Report {
	w.t.Helper()
	r, err := w.db.Query(w.t.Context(), q)
	if err != nil {
		w.t.Fatal(q.Command, err)
	}
	return r
}

// totals are the tokens of each client.
func (w *extWorld) totals() map[string]int64 {
	w.t.Helper()
	out := map[string]int64{}
	for _, g := range w.query(Request{Command: "usage", Group: "client"}).Groups {
		out[g.Key] = g.Total
	}
	return out
}

func (w *extWorld) wantTotals(what string, ide, cli int64) {
	w.t.Helper()
	got := w.totals()
	if got["ext.synth.ide"] != ide || got["ext.synth.cli"] != cli || got["claude"] != 77 {
		w.t.Fatalf("%s: %v, want %d and %d", what, got, ide, cli)
	}
}

// source finds what the report says about a client of the adapter.
func (w *extWorld) source(client string) Source {
	w.t.Helper()
	list := w.query(Request{Command: "status"}).Sources
	i := slices.IndexFunc(list, func(s Source) bool { return s.Client == client })
	if i < 0 {
		w.t.Fatalf("no source %s in %+v", client, list)
	}
	return list[i]
}

// wantNoSecrets looks at every byte of the index for what the adapter names.
func (w *extWorld) wantNoSecrets() {
	w.t.Helper()
	files, err := filepath.Glob(filepath.Join(w.db.dir, "usage-v3.db*"))
	if err != nil || len(files) == 0 {
		w.t.Fatal(files, err)
	}
	for _, name := range files {
		data := fileOf(w.t, name)
		for _, secret := range []string{"secret-person", "example.com", "private-project", "secret-key", "stderr"} {
			if bytes.Contains(data, []byte(secret)) {
				w.t.Errorf("%s holds %q", filepath.Base(name), secret)
			}
		}
	}
}

func TestAnAdapterFromItsBuildToItsRemoval(t *testing.T) {
	w := newExtWorld(t)
	if check := adapter.Check(t.Context(), w.bundle); !check.OK || check.Discovered.Profiles != 2 || len(check.Usage) != 2 || check.Usage[0].Events != 2 {
		t.Fatalf("%+v", check)
	}
	if list, err := adapter.ReadRegistry(w.db.dir); err != nil || len(list) != 0 {
		t.Fatal("checking registers nothing", list, err)
	}
	reg, err := adapter.AddAdapter(w.db.dir, w.bundle, adapter.Copied)
	if err != nil {
		t.Fatal(err)
	}
	w.sync()
	w.wantTotals("an adapter that is not enabled", 0, 0)
	if _, err = adapter.EnableAdapter(w.db.dir, reg.ID); err != nil {
		t.Fatal(err)
	}
	w.sync()
	w.wantTotals("the first reading", 660, 3003)
	w.checkQueries()
	w.checkReadings()
	w.wantNoSecrets()
	w.checkRemoval()
}

func (w *extWorld) checkQueries() {
	t := w.t
	t.Helper()
	for _, command := range []string{"usage", "discover", "models", "report", "economics", "windows", "activity", "status"} {
		for _, desktop := range []bool{false, true} {
			until := time.Now().UTC().Add(time.Second).Truncate(time.Millisecond)
			from := until.AddDate(0, 0, -3)
			w.query(Request{Command: command, Desktop: desktop, Now: until, From: &from, Until: &until})
		}
	}
	found := w.query(Request{Command: "discover"})
	if len(found.Quota) != 0 {
		t.Fatal("finding a subscription switched a check on")
	}
	signs := map[string][]string{}
	for _, one := range found.Found {
		signs[one.Subscription] = one.Signs
	}
	if !slices.Equal(signs["ext.synth.pro"], []string{"quota_reading", "usage", "adapter_discovery"}) || !slices.Equal(signs["ext.synth.team"], []string{"usage", "adapter_discovery"}) {
		t.Fatal(signs)
	}
	i := slices.IndexFunc(found.Sources, func(s Source) bool { return s.Client == "ext.synth.cli" })
	if i < 0 || found.Sources[i].Adapter != "synth" || found.Sources[i].Status != "ready" || !slices.Equal(found.Sources[i].Configured, []Connection{{"team", "synth-2"}}) {
		t.Fatalf("%+v", found.Sources)
	}
	if found.Catalog.Candidate("opencode", "synth") != "ext.synth.pro" {
		t.Fatal("the connection of a built-in client has no subscription")
	}
	speed := w.query(Request{Command: "models", Client: "ext.synth.ide"})
	if len(speed.Models) != 1 || speed.Models[0].Model != "synth-1" || speed.Totals.Total != 660 {
		t.Fatalf("%+v", speed.Models)
	}
	if inferred := w.query(Request{Command: "usage", Subscription: "ext.synth.team", Inferred: true}); inferred.Totals.Total != 3003 {
		t.Fatal(inferred.Totals)
	}
}

func (w *extWorld) checkReadings() {
	t := w.t
	t.Helper()
	list, err := w.db.ExtObservations(t.Context())
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	kinds := map[meter.ObservationKind]meter.Observation{list[0].Kind: list[0], list[1].Kind: list[1]}
	window, balance := kinds[meter.ObservationWindow], kinds[meter.ObservationBalance]
	if window.Adapter != "synth" || *window.UsedPercent != 25 || *balance.Remaining != 12.5 || balance.Account != window.Account {
		t.Fatalf("%+v", list)
	}
	r := w.query(Request{Command: "windows"})
	if len(r.Windows) != 1 || r.Windows[0].Subscription != "ext.synth.pro" || r.Windows[0].Stale || *r.Windows[0].Remaining != 75 {
		t.Fatalf("%+v", r.Windows)
	}
	states, err := w.db.AdapterStates(t.Context())
	if err != nil || len(states) != 1 || states[0].Observations != 2 || states[0].Discovered.Offers != 1 || states[0].Sources[1].Mode != adapter.ModeIncremental || states[0].Sources[1].Cursor.Offset != 3 {
		t.Fatalf("%+v %v", states, err)
	}
}

func (w *extWorld) checkRemoval() {
	t := w.t
	t.Helper()
	routes := w.query(Request{Command: "discover"}).Routes
	i := slices.IndexFunc(routes, func(r Route) bool { return r.Client == "ext.synth.ide" })
	if i < 0 || routes[i].Provider != "ext.synth.alpha" || routes[i].Candidate != "ext.synth.pro" {
		t.Fatalf("%+v", routes)
	}
	rule := meter.Binding{
		Client: "ext.synth.ide", Connection: "default", Profile: routes[i].Profile, RequestAccount: routes[i].RequestAccount,
		From: time.Now().AddDate(0, 0, -7), Subscription: "ext.synth.pro", Kind: "included",
	}
	if err := meter.SetBinding(w.db.dir, rule); err != nil {
		t.Fatal(err)
	}
	w.scanBuiltIn() // the usual scan takes the rule for every request
	if _, err := adapter.RemoveAdapter(w.db.dir, "synth"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(w.db.dir, adapter.BundlesDir, "synth")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the copy stays", err)
	}
	w.sync()
	w.wantTotals("after the removal", 660, 3003)
	r := w.query(Request{Command: "usage", Subscription: "ext.synth.pro"})
	if r.Totals.Total != 660 {
		t.Fatal("the rule is gone", r.Totals)
	}
	if client, ok := r.Catalog.Client("ext.synth.ide"); !ok || client.Name.EN != "Synth IDE" {
		t.Fatal("the name is gone", client)
	}
	if slices.ContainsFunc(r.Sources, func(s Source) bool { return s.Adapter == "synth" }) {
		t.Fatal("a source without an adapter is still shown", r.Sources)
	}
	for _, one := range w.query(Request{Command: "discover"}).Found {
		if slices.Contains(one.Signs, "adapter_discovery") {
			t.Fatal("it is still said to see something", one)
		}
	}
	if p, err := meter.ReadPreferences(w.db.dir); err != nil || len(p.Bindings) != 1 || p.Bindings[0].Client != "ext.synth.ide" {
		t.Fatal(p.Bindings, err)
	}
}

func TestReadingAnAdapterAgainChangesNothing(t *testing.T) {
	w := newExtWorld(t)
	w.install()
	w.sync()
	if _, err := w.db.db.ExecContext(t.Context(), "DELETE FROM ext_cursors"); err != nil {
		t.Fatal(err)
	}
	w.sync()
	w.wantTotals("a reading from the beginning", 660, 3003)
	w.log("ide", 100, 10, 200, 20, 300, 30, 5, 5)
	w.log("cli", 1, 1)
	w.sync()
	w.wantTotals("one more request, and another snapshot", 670, 2)
}

func TestABrokenSnapshotLeavesTheOneBefore(t *testing.T) {
	w := newExtWorld(t)
	w.install()
	w.sync()
	w.log("cli", 7, 7, 7, 7)
	for fault, code := range map[string]string{"truncated": "invalid_protocol", "another": "snapshot_changed"} {
		w.fault(fault)
		if err := w.db.SyncAdaptersOnce(t.Context()); err == nil {
			t.Fatal(fault, "goes unnoticed")
		}
		w.wantTotals(fault, 660, 3003)
		if s := w.source("ext.synth.cli"); s.Status != "restricted" || s.Errors[code] != 1 || s.LastSuccess.IsZero() {
			t.Fatalf("%s: %+v", fault, s)
		}
		if s := w.source("ext.synth.ide"); s.Status != "ready" || s.Failed != 0 {
			t.Fatalf("%s: its neighbour has %+v", fault, s)
		}
	}
	w.fault("")
	w.sync()
	w.wantTotals("a whole snapshot", 660, 28)
}

func TestAnAdapterThatMisbehavesCostsOnlyItself(t *testing.T) {
	w := newExtWorld(t)
	w.install()
	w.sync()
	w.log("ide", 100, 10, 200, 20, 300, 30, 5, 5)
	w.fault("tokens")
	if err := w.db.SyncAdaptersOnce(t.Context()); !errors.Is(err, adapter.ErrResult) {
		t.Fatal(err)
	}
	w.wantTotals("figures that cannot be", 660, 3003)
	if s := w.source("claude"); s.Status != "ready" || s.Failed != 0 {
		t.Fatalf("%+v", s)
	}
	for fault, code := range map[string]string{"crash": "adapter_failed", "impostor": "invalid_result"} {
		w.fault(fault)
		if err := w.db.SyncAdaptersOnce(t.Context()); err == nil {
			t.Fatal(fault, "goes unnoticed")
		}
		if states, err := w.db.AdapterStates(t.Context()); err != nil || states[0].LastError != code || states[0].Discovered.Profiles != 2 {
			t.Fatalf("%s: %+v %v", fault, states, err)
		}
		w.wantTotals(fault, 660, 3003)
	}
	w.fault("")
	w.sync()
	w.wantTotals("all is well again", 670, 3003)
	w.wantNoSecrets()
}

// Paths are kept out wherever a name can be, and out of what is said about a
// line that breaks the protocol.
func TestAProgramCannotNameAFolder(t *testing.T) {
	w := newExtWorld(t)
	w.install()
	w.fault("paths")
	w.sync()
	w.wantTotals("names that are paths", 660, 3003)
	wantNoTrace(t, w.db, "secret-person")
	w.log("ide", 100, 10, 200, 20, 300, 30, 5, 5)
	w.fault("field")
	if err := w.db.SyncAdaptersOnce(t.Context()); !errors.Is(err, adapter.ErrProtocol) || !strings.Contains(err.Error(), "unknown field") || strings.Contains(err.Error(), "secret-person") {
		t.Fatal(err)
	}
	wantNoTrace(t, w.db, "secret-person")
	w.wantNoSecrets()
}

func TestAProgramThatChangedIsNotRun(t *testing.T) {
	w := newExtWorld(t)
	reg := w.install()
	w.sync()
	program(t, reg.Entrypoint[0], append(fileOf(t, reg.Entrypoint[0]), 'x'))
	w.log("cli", 1, 1)
	if err := w.db.SyncAdaptersOnce(t.Context()); !errors.Is(err, adapter.ErrDigestMismatch) {
		t.Fatal(err)
	}
	w.wantTotals("a changed program", 660, 3003)
	if s := w.source("ext.synth.cli"); s.Errors["digest_mismatch"] != 1 {
		t.Fatalf("%+v", s)
	}
	if _, err := adapter.EnableAdapter(w.db.dir, reg.ID); !errors.Is(err, adapter.ErrDigestMismatch) {
		t.Fatal("it can be enabled as it is", err)
	}
	w.install()
	w.sync()
	w.wantTotals("added again", 660, 2)
}

func TestAnOfflineRunReachesNobody(t *testing.T) {
	w := newExtWorld(t)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	writeProfileFixture(t, filepath.Join(w.home, ".synth", "address"), listener.Addr().String())
	w.install()
	w.fault("network")
	w.sync()
	want := "network_open"
	if adapter.SystemIsolation().BlocksNetwork {
		want = "network_blocked"
	}
	if r := w.query(Request{Command: "usage"}); r.Coverage.Reasons[want] == 0 || r.MetricState != "partial" {
		t.Fatal(want, r.Coverage)
	}
}

// An online query is only ever asked for, and it alone sees the variables.
func TestQuotasOfAnAdapterAreOnlyAskedFor(t *testing.T) {
	w := newExtWorld(t)
	a := adapter.NewExecAdapter(w.install())
	found, err := a.Discover(t.Context())
	if err != nil || len(found.Offers) != 1 {
		t.Fatal(found, err)
	}
	req := adapter.QuotaRequest{QuotaOffer: found.Offers[0]}
	online, err := a.ReadQuota(t.Context(), req)
	if err != nil || online.Code != "" || len(online.Observations) != 1 || *online.Observations[0].UsedPercent != 50 || online.Observations[0].Account != req.Account {
		t.Fatalf("%+v %v", online, err)
	}
	if online.Subject == "" || strings.Contains(online.Subject, "secret") {
		t.Fatal("the login is told as it is", online.Subject)
	}
	local, err := a.ReadLocalQuota(t.Context(), req)
	if err != nil || len(local.Observations) != 1 || *local.Observations[0].UsedPercent != 40 {
		t.Fatalf("%+v %v", local, err)
	}
}
