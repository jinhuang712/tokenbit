package adapter

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestARegistryThatWasEditedIsRefused(t *testing.T) {
	data := t.TempDir()
	if list, err := ReadRegistry(data); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	from, _ := source(t, acmeManifest())
	if _, err := AddAdapter(data, from, Copied); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(data, RegistryFile)
	whole := read(t, name)
	for what, edit := range map[string][2]string{
		"an unknown field":       {`"enabled": false`, `"enabled": false, "trusted": true`},
		"another program":        {program(filepath.Join(data, BundlesDir, "acme")), "/bin/sh"},
		"another argument":       {`"--quiet"`, `"--all"`},
		"another schema":         {`"schema_version": 1`, `"schema_version": 2`},
		"a digest that is none":  {`"binary_sha256": "`, `"binary_sha256": "x`},
		"one more capability":    {`"quota.local",`, ``},
		"more than its manifest": {`"ACME_API_KEY"`, `"ACME_API_KEY", "OTHER_KEY"`},
	} {
		text := strings.Replace(whole, edit[0], edit[1], 1)
		if text == whole && runtime.GOOS != windowsOS {
			t.Fatal("nothing to edit for", what)
		}
		if text == whole {
			continue // the paths are written in another way there
		}
		write(t, name, text, 0o600)
		if list, err := ReadRegistry(data); len(list) != 0 || what == "another schema" && !errors.Is(err, ErrRegistry) {
			t.Errorf("%s is accepted: %v", what, err)
		}
		if _, err := EnableAdapter(data, "acme"); !errors.Is(err, ErrRegistry) {
			t.Errorf("%s can be enabled: %v", what, err)
		}
	}
}

// One entry that is damaged is the matter of one adapter.
func TestADamagedEntryCostsOnlyItself(t *testing.T) {
	data := t.TempDir()
	for _, id := range []string{"acme", "bent", "fine"} {
		m := acmeManifest()
		m.ID = id
		from, _ := source(t, m)
		if _, err := AddAdapter(data, from, Copied); err != nil {
			t.Fatal(err)
		}
	}
	name := filepath.Join(data, RegistryFile)
	bent := strings.Replace(read(t, name), `"id": "bent"`, `"trusted": true, "id": "bent"`, 1)
	nameless := strings.Replace(bent, `"adapters": [`, `"adapters": [ 7,`, 1)
	write(t, name, nameless, 0o600)
	all, err := LoadRegistry(data)
	if err != nil || len(all.Adapters) != 2 || all.Adapters[0].ID != "acme" || !slices.Equal(all.Broken, []string{"", "bent"}) {
		t.Fatalf("%+v %v", all, err)
	}
	// Whatever is done to the others leaves it as it is.
	if _, err := EnableAdapter(data, "fine"); err != nil {
		t.Fatal(err)
	}
	if _, err := FindAdapter(data, "bent"); !errors.Is(err, ErrRegistry) {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, name), `"trusted": true`) {
		t.Fatal("an entry was lost")
	}
	if gone, err := RemoveAdapter(data, "bent"); err != nil || gone.ID != "bent" {
		t.Fatal(gone, err)
	}
	if _, err := os.Stat(filepath.Join(data, BundlesDir, "bent")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("its copy stays:", err)
	}
	if all, err = LoadRegistry(data); err != nil || len(all.Adapters) != 2 || !all.Adapters[1].Enabled || len(all.Broken) != 1 {
		t.Fatalf("%+v %v", all, err)
	}
	for _, id := range []string{"", "bent"} {
		if _, err := RemoveAdapter(data, id); !errors.Is(err, ErrUnknownAdapter) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestTwoEntriesOfOneNameAreBothRefused(t *testing.T) {
	data := t.TempDir()
	from, _ := source(t, acmeManifest())
	reg, err := AddAdapter(data, from, Copied)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveEntries(data, []registryEntry{{reg: reg}, {reg: reg}}); err != nil {
		t.Fatal(err)
	}
	if all, err := LoadRegistry(data); err != nil || len(all.Adapters) != 0 || len(all.Broken) != 2 {
		t.Fatalf("%+v %v", all, err)
	}
	// Adding it again settles which one counts.
	if _, err := AddAdapter(data, from, Copied); err != nil {
		t.Fatal(err)
	}
	if all, err := LoadRegistry(data); err != nil || len(all.Adapters) != 1 || len(all.Broken) != 0 {
		t.Fatalf("%+v %v", all, err)
	}
}
