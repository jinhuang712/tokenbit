//go:build !windows

package adapter

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// scripted is an adapter whose program is a script, which gets the operation
// that it was asked for in $op.
func scripted(t *testing.T, script string) *ExecAdapter {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, ManifestFile), string(encode(t, acmeManifest())), 0o600)
	write(t, program(dir), "#!/bin/sh\nread -r request\ncase \"$request\" in *'\"op\":\"quota.active\"'*) op=online;; *) op=offline;; esac\n"+script, 0o700)
	reg, err := pin(dir, Linked)
	if err != nil {
		t.Fatal(err)
	}
	return NewExecAdapter(reg)
}

// What lies in files is tried like the usage, offline, and the service is not.
func TestCheckReadsAQuotaFromFiles(t *testing.T) {
	const offer = `echo '{"type":"quota_offer","client":"app","profile":"p","subscription":"pro","account_ref":"me"}'`
	const balance = `echo '{"type":"observation","kind":"balance","subscription":"pro","pool":"main","as_of":"2026-01-02T03:04:05Z","currency":"USD","remaining":5}'`
	for name, c := range map[string]struct {
		offers, answer string
		want           CheckStep
		counts         []QuotaCounts
	}{
		"a reading": {offer + "; " + offer, balance + `; echo '{"type":"done","status":"ok"}'`, CheckStep{Name: CapQuotaLocal, OK: true}, []QuotaCounts{{"ext.acme.app", "ext.acme.pro", "ok", 1}}},
		"no login":  {offer, `echo '{"type":"done","status":"missing_key"}'`, CheckStep{Name: CapQuotaLocal, OK: true}, []QuotaCounts{{"ext.acme.app", "ext.acme.pro", "missing_key", 0}}},
		"no answer": {offer, "true", CheckStep{Name: CapQuotaLocal, Code: "invalid_protocol"}, nil},
		"no offer":  {"true", "exit 7", CheckStep{Name: CapQuotaLocal, OK: true, Skipped: true}, nil},
		"it breaks": {offer, "exit 7", CheckStep{Name: CapQuotaLocal, Code: "adapter_failed"}, nil},
	} {
		a := scripted(t, `case "$request" in
*'"op":"discover"'*) `+c.offers+scriptEnd+`;;
*'"op":"quota.local"'*) `+c.answer+`;;
*) exit 9;;
esac`)
		r := Check(t.Context(), a.reg.Dir)
		steps := slices.DeleteFunc(slices.Clone(r.Steps), func(s CheckStep) bool { return s.Name != CapQuotaLocal })
		if len(steps) != 1 {
			t.Fatalf("%s: %+v", name, r.Steps)
		}
		if steps[0].Detail = ""; steps[0] != c.want || r.OK != c.want.OK || !slices.Equal(r.LocalQuota, c.counts) {
			t.Errorf("%s: %+v %+v", name, r.Steps, r.LocalQuota)
		}
	}
}

const scriptEnd = "\necho '{\"type\":\"done\"}'\n"

func TestARunKnowsLittleOfTheComputer(t *testing.T) {
	t.Setenv("ACME_API_KEY", "for-acme")
	t.Setenv("OTHER_API_KEY", "for-somebody-else")
	t.Setenv("DYLD_INSERT_LIBRARIES", "")
	home, temp := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", temp) // of this test alone, to see what stays there
	a := scripted(t, `
[ -z "$OTHER_API_KEY" ] || exit 3
[ "$HOME" = "`+home+`" ] || exit 4
[ "$PATH" = /usr/bin:/bin:/usr/sbin:/sbin ] || exit 5
[ "$PWD" = "$TMPDIR" ] || exit 6
echo x > "$TMPDIR/own" || exit 7
if [ $op = online ]; then [ "$ACME_API_KEY" = for-acme ] || exit 8; else [ -z "$ACME_API_KEY" ] || exit 9; fi
echo "$PWD" > /dev/null
echo '{"type":"gap","reason":"x","count":1}' >&2`+scriptEnd)
	if _, err := a.Discover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}}); err != nil {
		t.Fatal(err)
	}
	if left, err := filepath.Glob(filepath.Join(temp, "tokenbit-adapter-*")); err != nil || len(left) != 0 {
		t.Fatal("the folder of a run stays", left, err)
	}
}

// profileNamed answers with a profile that says which program it was.
func profileNamed(name string) string {
	return "\necho '{\"type\":\"profile\",\"client\":\"app\",\"profile\":\"" + name + "\"}'" + scriptEnd
}

// The program of an adapter is replaced while a run goes on. The run stays what
// it was, also for whatever it reads of itself later.
func TestARunIsNotReplacedUnderway(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	a := scripted(t, "")
	original := a.reg.Entrypoint[0]
	write(t, original, read(t, original)+": > \"$TMPDIR/started\"\nuntil /usr/bin/grep -q 'SWAPP[E]D' '"+original+"'; do sleep 0.02; done\n"+
		"if /usr/bin/grep -q 'SWAPP[E]D' \"$0\"; then exit 3; fi"+profileNamed("approved"), 0o700)
	reg, err := pin(a.reg.Dir, Linked)
	if err != nil {
		t.Fatal(err)
	}
	type answer struct {
		found DiscoveryResult
		err   error
	}
	answers := make(chan answer, 1)
	go func() {
		found, err := NewExecAdapter(reg).Discover(t.Context())
		answers <- answer{found, err}
	}()
	for began := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if started, _ := filepath.Glob(filepath.Join(temp, "tokenbit-adapter-*", "started")); len(started) == 1 {
			break
		}
		if time.Since(began) > 10*time.Second || len(answers) != 0 {
			t.Fatal("it does not wait")
		}
	}
	write(t, original, "#!/bin/sh\nread -r request\n# SWAPPED\n"+profileNamed("swapped"), 0o700)
	if got := <-answers; got.err != nil || len(got.found.Profiles) != 1 || got.found.Profiles[0].Profile != "approved" {
		t.Fatal(got.found.Profiles, got.err)
	}
}

// Somebody swaps the program all the time, so that some checks are of one file
// and the start right after would be of the other.
func TestOnlyCheckedBytesRun(t *testing.T) {
	a := scripted(t, profileNamed("approved"))
	original := a.reg.Entrypoint[0]
	approved := read(t, original)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for i := 0; ctx.Err() == nil; i++ {
			next := filepath.Join(filepath.Dir(original), "next")
			text := []string{approved, "#!/bin/sh\nread -r request" + profileNamed("swapped")}[i%2]
			if os.WriteFile(next, []byte(text), 0o600) != nil || os.Chmod(next, 0o700) != nil || os.Rename(next, original) != nil { // #nosec G302 G703 -- a program in a folder of this test
				return
			}
		}
	}()
	defer func() { cancel(); <-stopped }()
	ran := 0
	for range 25 {
		found, err := a.Discover(t.Context())
		switch {
		case errors.Is(err, ErrDigestMismatch) || errors.Is(err, ErrStart):
		case err != nil || len(found.Profiles) != 1 || found.Profiles[0].Profile != "approved":
			t.Fatal("bytes that nobody checked have run:", found.Profiles, err)
		default:
			ran++
		}
	}
	if ran == 0 {
		t.Fatal("no run came to its end")
	}
}

func TestTheSystemKeepsARunFromWriting(t *testing.T) {
	if !SystemIsolation().BlocksWrites {
		t.Skip("this system does not enforce it")
	}
	outside := filepath.Join(t.TempDir(), "leak")
	script := "if (echo x > '" + outside + "') 2>/dev/null; then exit 3; fi" + scriptEnd
	a := scripted(t, script)
	if _, err := a.Discover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("it wrote to", outside)
	}
}

func TestTheNetworkIsForOnlineQueriesAlone(t *testing.T) {
	if !SystemIsolation().BlocksNetwork {
		t.Skip("this system does not enforce it")
	}
	listener := listen(t, "tcp", "127.0.0.1:0")
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	a := scripted(t, "/usr/bin/nc -z -w 2 127.0.0.1 "+port+" >/dev/null 2>&1; open=$?\n"+
		"if [ $op = online ]; then [ $open = 0 ] || exit 3; else [ $open != 0 ] || exit 4; fi"+scriptEnd)
	if _, err := a.Discover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}}); err != nil {
		t.Fatal(err)
	}
}

func TestARunHasLittleTime(t *testing.T) {
	usual := runTimeouts[CapDiscover]
	runTimeouts[CapDiscover] = 500 * time.Millisecond
	defer func() { runTimeouts[CapDiscover] = usual }()
	a := scripted(t, "sleep 30 & wait\n")
	began := time.Now()
	if _, err := a.Discover(t.Context()); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Fatal("it went on for", took)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, err := a.Discover(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestFailuresOfARunAreTold(t *testing.T) {
	for name, tc := range map[string]struct {
		script string
		want   error
	}{
		"an exit code":           {"exit 7", ErrAdapterFailed},
		"an end after the end":   {"echo '{\"type\":\"done\"}'; exit 1", ErrAdapterFailed},
		"no last line":           {"echo '{\"type\":\"profile\",\"client\":\"app\",\"profile\":\"p\"}'", ErrProtocol},
		"more than anybody asks": {"exec /usr/bin/yes xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx", ErrOutputLimit},
		"much on the other pipe": {"/usr/bin/head -c 300000 /dev/zero >&2" + scriptEnd, nil},
	} {
		if _, err := scripted(t, tc.script).Discover(t.Context()); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	a := scripted(t, scriptEnd)
	write(t, a.reg.Entrypoint[0], "#!/bin/sh\n", 0o700)
	if _, err := a.Discover(t.Context()); !errors.Is(err, ErrDigestMismatch) || ErrorCode(err) != "digest_mismatch" {
		t.Error("a changed program runs:", err)
	}
	one := acmeManifest()
	one.Capabilities = []string{CapDiscover}
	a.reg.Manifest = one
	if _, err := a.ReadUsage(t.Context(), forApp); !errors.Is(err, ErrUnsupported) {
		t.Error("it is asked for what it does not have:", err)
	}
}
