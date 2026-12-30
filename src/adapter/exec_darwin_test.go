package adapter

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Whatever a run cannot do by itself, it could ask somebody outside of the
// sandbox to do: an app that it opens or commands, launchd, or the service that
// writes preferences.
func TestNobodyOutsideActsForARun(t *testing.T) {
	marks := t.TempDir()
	app := filepath.Join(t.TempDir(), "Probe.app")
	name := fmt.Sprintf("test.tokenbit.probe%d", time.Now().UnixNano())
	write(t, filepath.Join(app, "Contents", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>CFBundleExecutable</key><string>probe</string><key>CFBundleIdentifier</key><string>`+name+`</string>
<key>CFBundlePackageType</key><string>APPL</string><key>LSUIElement</key><true/></dict></plist>`, 0o600)
	write(t, filepath.Join(app, "Contents", "MacOS", "probe"), "#!/bin/sh\n/usr/bin/touch '"+marks+"/opened'\n", 0o700)
	t.Cleanup(func() { // in case something got through
		_ = launchctl("remove", name).Run()
		if home, err := os.UserHomeDir(); err == nil && defaults("delete", name).Run() == nil {
			_ = os.Remove(filepath.Join(home, "Library", "Preferences", name+".plist"))
		}
	})
	for what, command := range map[string]string{
		"open":        "/usr/bin/open -g -n '" + app + "'",
		"launchd":     "/bin/launchctl submit -l " + name + " -- /usr/bin/touch '" + marks + "/launchd'",
		"AppleEvents": "/usr/bin/osascript -e 'tell application \"Finder\" to count windows'",
		"preferences": "/usr/bin/defaults write " + name + " x 1",
	} {
		t.Run(what, func(t *testing.T) {
			a := scripted(t, "if "+command+" >/dev/null 2>&1; then exit 3; fi"+scriptEnd)
			if _, err := a.Discover(t.Context()); err != nil {
				t.Error("offline:", err)
			}
			if _, err := a.ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}}); err != nil {
				t.Error("online:", err)
			}
		})
	}
	time.Sleep(time.Second) // an app or a job would take a moment
	if left, err := os.ReadDir(marks); err != nil || len(left) != 0 {
		t.Fatal("somebody acted for it:", left, err)
	}
	if defaults("read", name).Run() == nil {
		t.Fatal("it changed a preference")
	}
}

func launchctl(args ...string) *exec.Cmd {
	cmd := exec.CommandContext(context.Background(), "/bin/launchctl") // also after the test
	cmd.Args = append(cmd.Args, args...)
	return cmd
}

func defaults(args ...string) *exec.Cmd {
	cmd := exec.CommandContext(context.Background(), "/usr/bin/defaults")
	cmd.Args = append(cmd.Args, args...)
	return cmd
}

// A Unix socket leads to programs that do as they are told, such as Docker. An
// online query has the network alone, and with it the names of hosts.
func TestNoRunSpeaksToAnotherProgram(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "tb") // the path of a socket has to be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	listener := listen(t, "unix", socket)
	reached := make(chan struct{}, 8)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
			reached <- struct{}{}
		}
	}()
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal("nobody could reach it anyway:", err)
	}
	_ = conn.Close()
	<-reached
	// The system asks for names through a socket of its own, which has to stay.
	a := scripted(t, "if /usr/bin/nc -U -w 2 '"+socket+"' </dev/null >/dev/null 2>&1; then exit 3; fi\n"+
		"/usr/bin/nc -U -w 2 /private/var/run/mDNSResponder </dev/null >/dev/null 2>&1; names=$?\n"+
		"if [ $op = online ]; then [ $names = 0 ] || exit 4; else [ $names != 0 ] || exit 5; fi"+scriptEnd)
	if _, err := a.Discover(t.Context()); err != nil {
		t.Error("offline:", err)
	}
	if _, err := a.ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}}); err != nil {
		t.Error("online:", err)
	}
	if len(reached) != 0 {
		t.Fatal("a run reached it")
	}
}

// A run may write to its folder, where its own program is too. That one was
// checked before and stays as it is, by any name.
func TestARunCannotChangeItsOwnProgram(t *testing.T) {
	for what, try := range map[string]string{
		"write": `echo x > "$0"`,
		"mode":  `/bin/chmod 700 "$0"`,
		"move":  `/bin/mv "$0" "$TMPDIR/other"`,
		"link":  `/bin/ln "$0" "$TMPDIR/other"`,
		"swap":  `echo x > "$TMPDIR/other" && /bin/mv -f "$TMPDIR/other" "$0"`,
	} {
		a := scripted(t, "case \"$0\" in \"$TMPDIR\"/*) ;; *) exit 4;; esac\n"+
			"echo x > \"$TMPDIR/own\" || exit 5\n"+
			"if ("+try+") 2>/dev/null; then exit 3; fi"+scriptEnd)
		if _, err := a.Discover(t.Context()); err != nil {
			t.Error(what, "offline:", err)
		}
		if _, err := a.ReadQuota(t.Context(), QuotaRequest{QuotaOffer{Subscription: "ext.acme.pro", Client: "ext.acme.app", Profile: "p", Account: "me"}}); err != nil {
			t.Error(what, "online:", err)
		}
	}
}
