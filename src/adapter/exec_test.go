package adapter

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The child holds a connection, which ends when the system ends the child. An
// online query is the one run that may have a connection everywhere.
func TestARunTakesItsChildrenAlong(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	m := acmeManifest()
	m.Entrypoint = m.Entrypoint[:1]
	write(t, filepath.Join(dir, ManifestFile), string(encode(t, m)), 0o600)
	goTool(t, "", "build", "-o", program(dir), "./testdata/tree")
	listener := listen(t, "tcp", "127.0.0.1:0")
	write(t, filepath.Join(home, ".acme", "address"), listener.Addr().String(), 0o600)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	usual := runTimeouts[CapQuotaActive]
	runTimeouts[CapQuotaActive] = 3 * time.Second
	defer func() { runTimeouts[CapQuotaActive] = usual }()
	reg, err := pin(dir, Linked)
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		_, err := NewExecAdapter(reg).ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}})
		ended <- err
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := <-ended; !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("the child goes on after its run:", err)
	}
}

// listen waits for connections on this computer until the test ends.
func listen(t *testing.T, network, address string) net.Listener {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), network, address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

// goTool runs the go command in a folder, without what the environment adds.
func goTool(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go")
	cmd.Args = append(cmd.Args, args...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go %v: %v\n%s", args, err, out)
	}
}
