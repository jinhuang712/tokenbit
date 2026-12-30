package adapter

import (
	"errors"
	"os"
	"runtime"
	"slices"
	"testing"
)

func TestCheckSaysHowFarItCame(t *testing.T) {
	steps := func(m Manifest) (list []string) {
		t.Helper()
		from, trace := source(t, m)
		r := Check(t.Context(), from)
		if r.OK != !slices.ContainsFunc(r.Steps, func(s CheckStep) bool { return !s.OK }) || r.Adapter != m.ID {
			t.Fatalf("%+v", r)
		}
		for _, s := range r.Steps {
			list = append(list, s.Name+" "+s.Code)
		}
		if _, err := os.Stat(trace); m.Can(CapDiscover) == errors.Is(err, os.ErrNotExist) && SystemIsolation().Level == "process_group" {
			t.Fatal("it runs only what the manifest has:", err)
		}
		return list
	}
	deaf := acmeManifest()
	deaf.Capabilities = []string{CapUsage}
	deaf.Network = NetworkPolicy{}
	if got := steps(deaf); !slices.Equal(got, []string{"manifest ", "entrypoint ", "discover "}) {
		t.Fatal(got)
	}
	if runtime.GOOS == windowsOS {
		return // the program of this test is a script
	}
	if got := steps(acmeManifest()); got[2] != "discover adapter_failed" && got[2] != "discover invalid_protocol" {
		t.Fatal(got)
	}
	empty := Check(t.Context(), t.TempDir())
	if empty.OK || len(empty.Steps) != 1 || empty.Steps[0].Code != "invalid_manifest" {
		t.Fatalf("%+v", empty)
	}
}
