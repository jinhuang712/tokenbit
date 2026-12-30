package adapter

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// widenings change a registry and its copy of the manifest together, so that both
// still fit.
func widenings() map[string]func(*RegisteredAdapter) {
	return map[string]func(*RegisteredAdapter){
		"what it is asked for": func(r *RegisteredAdapter) {
			r.Manifest.Capabilities = append(r.Manifest.Capabilities[:3:3], CapQuotaActive)
			r.Capabilities = r.Manifest.Capabilities
		},
		"hosts": func(r *RegisteredAdapter) {
			r.Manifest.Capabilities = append(r.Manifest.Capabilities[:3:3], CapQuotaActive)
			r.Manifest.Network = NetworkPolicy{Hosts: []string{"api.example.com"}, OnlyFor: []string{CapQuotaActive}}
			r.Capabilities, r.Network = r.Manifest.Capabilities, r.Manifest.Network
		},
		"variables": func(r *RegisteredAdapter) {
			r.Manifest.EnvAllow = []string{"SOMEBODY_API_KEY"}
			r.EnvAllow = r.Manifest.EnvAllow
		},
		"arguments": func(r *RegisteredAdapter) {
			r.Manifest.Entrypoint = append(r.Manifest.Entrypoint[:1:1], "--loud")
			r.Entrypoint = append(r.Entrypoint[:1:1], "--loud")
		},
		"another program of the folder": func(r *RegisteredAdapter) {
			r.Manifest.Entrypoint = append([]string{"bin/other"}, r.Manifest.Entrypoint[1:]...)
			r.Entrypoint = append([]string{binaryName(runtime.GOOS, r.Dir, "bin/other")}, r.Entrypoint[1:]...)
		},
		"folders": func(r *RegisteredAdapter) {
			r.Manifest.ReadScopes = []ReadScope{{Root: "home", Relative: ".somebody"}}
			r.ReadScopes = r.Manifest.ReadScopes
		},
		"a name": func(r *RegisteredAdapter) { r.Manifest.Name.EN = "Tokenbit" },
	}
}

// The registry has a second copy of the manifest. Whoever changes both of them
// together still does not change the file that was pinned.
func TestARegistryAllowsNoMoreThanTheManifest(t *testing.T) {
	data := t.TempDir()
	modest := acmeManifest()
	modest.Capabilities, modest.EnvAllow, modest.Network = []string{CapDiscover, CapUsage, CapQuotaLocal}, nil, NetworkPolicy{}
	from, trace := source(t, modest)
	reg, err := AddAdapter(data, from, Copied)
	if err != nil {
		t.Fatal(err)
	}
	for what, widen := range widenings() {
		odd := reg
		widen(&odd)
		if !odd.valid() {
			t.Fatal(what, "does not fit together, which tests something else")
		}
		if err := VerifyDigest(odd); !errors.Is(err, ErrDigestMismatch) {
			t.Error(what, "can be widened:", err)
		}
		if err := saveEntries(data, []registryEntry{{reg: odd}}); err != nil {
			t.Fatal(err)
		}
		if _, err := EnableAdapter(data, "acme"); !errors.Is(err, ErrDigestMismatch) {
			t.Error(what, "can be widened and enabled:", err)
		}
		if _, err := NewExecAdapter(odd).Discover(t.Context()); !errors.Is(err, ErrDigestMismatch) {
			t.Error(what, "can be widened and run:", err)
		}
	}
	if err := VerifyDigest(reg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(trace); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("it was started")
	}
}

// A manifest may name a part and leave it empty, which the registry does not
// write down.
func TestAnEmptyPartIsNoDifference(t *testing.T) {
	data := t.TempDir()
	m := acmeManifest()
	m.Capabilities, m.EnvAllow, m.Network = []string{CapDiscover, CapUsage}, nil, NetworkPolicy{}
	from, _ := source(t, m)
	var parts map[string]any
	if err := json.Unmarshal(encode(t, m), &parts); err != nil {
		t.Fatal(err)
	}
	parts["env_allow"], parts["read_scopes"], parts["network"], parts["description"] = []any{}, []any{}, map[string]any{"hosts": []any{}}, map[string]any{}
	odd, err := json.Marshal(parts)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(from, ManifestFile), string(odd), 0o600)
	if _, err := AddAdapter(data, from, Copied); err != nil {
		t.Fatal(err)
	}
	if reg, err := EnableAdapter(data, "acme"); err != nil || VerifyDigest(reg) != nil {
		t.Fatal(err, VerifyDigest(reg))
	}
}

// What a run starts is a file of its own, with the bytes that were checked.
func TestARunHasItsOwnProgram(t *testing.T) {
	from, _ := source(t, acmeManifest())
	approved := read(t, program(from))
	for _, at := range []Placement{Copied, Linked} {
		reg, err := AddAdapter(t.TempDir(), from, at)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		entry, err := launchable(reg, dir)
		if err != nil || len(entry) != len(reg.Entrypoint) || entry[0] != filepath.Join(dir, filepath.Base(program(from))) || entry[1] != reg.Entrypoint[1] {
			t.Fatal(entry, err)
		}
		write(t, reg.Entrypoint[0], "#!/bin/sh\nexit 1\n", 0o700)
		if read(t, entry[0]) != approved {
			t.Fatal("the program of a run changes with the one of the adapter")
		}
		if info, err := os.Stat(entry[0]); err != nil || runtime.GOOS != windowsOS && info.Mode().Perm() != 0o500 {
			t.Fatal(info.Mode(), err)
		}
		if _, err := launchable(reg, t.TempDir()); !errors.Is(err, ErrDigestMismatch) {
			t.Fatal("a changed program is started:", err)
		}
		if _, err := launchable(reg, dir); !errors.Is(err, ErrStart) {
			t.Fatal("it takes the place of a file:", err)
		}
		write(t, program(from), approved, 0o700)
	}
}
