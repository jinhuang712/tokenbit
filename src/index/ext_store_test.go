package index

import (
	"errors"
	"slices"
	"testing"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

func TestSourcesSayHowTheyAre(t *testing.T) {
	db, reg := prepared(t)
	broken, count := true, map[string]int{}
	reader := pair(reg, &broken, count)
	if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); !errors.Is(err, adapter.ErrAdapterFailed) {
		t.Fatal(err)
	}
	profile := func(name string) Source {
		t.Helper()
		list := read(t, db, Filter{}).Sources
		i := slices.IndexFunc(list, func(s Source) bool { return s.Profile == name })
		if i < 0 {
			t.Fatal("no source", name, list)
		}
		return list[i]
	}
	if s := profile("bad"); s.Status != extRestricted || s.Failed != 1 {
		t.Fatalf("%+v", s)
	}
	// A profile that is gone has nothing left that could fail.
	reader.found = reader.found[1:]
	if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); err != nil {
		t.Fatal(err)
	}
	if s := profile("bad"); s.Status != extNotFound || s.Failed != 0 || len(s.Errors) != 0 {
		t.Fatalf("%+v", s)
	}
	// A client that is off stays off, however often the registry is read.
	turnOff(t, db, `"ext.acme.app"`)
	if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); err != nil {
		t.Fatal(err)
	}
	mark := func() {
		t.Helper()
		all, err := adapter.LoadRegistry(db.dir)
		if err == nil {
			err = db.markAdapters(t.Context(), all)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if mark(); profile("good").Status != extDisabled {
			t.Fatalf("%+v", profile("good"))
		}
	}
	turnOff(t, db, "")
	if mark(); profile("good").Status != extIndexing {
		t.Fatalf("%+v", profile("good"))
	}
}

func TestAnAdapterThatNeverLooksLosesNoSource(t *testing.T) {
	db, reg := prepared(t)
	reader := &fakeReader{reg: reg, looks: make(chan string, 8)}
	reader.reg.Manifest.Capabilities = []string{adapter.CapUsage}
	handOver(t, db, reg, handed("1", "app"))
	for range 2 {
		if err := db.syncAdapter(t.Context(), reader.reg, reader, nil).failure(); err != nil {
			t.Fatal(err)
		}
		if s := stateOf(t, db, "ext.acme.app"); s.Status != extReady || len(reader.looks) != 0 {
			t.Fatalf("%+v", s)
		}
	}
	// Nor does one that looks, but is told of another profile by hand.
	reader.found = []adapter.ProfileDiscovery{{Client: "ext.acme.cli", Profile: "p"}}
	if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); err != nil {
		t.Fatal(err)
	}
	if s := stateOf(t, db, "ext.acme.app"); s.Status != extReady {
		t.Fatalf("%+v", s)
	}
	// Nothing comes that could end a status of waiting.
	for _, on := range []bool{false, true} {
		all, err := adapter.LoadRegistry(db.dir)
		if err != nil {
			t.Fatal(err)
		}
		all.Adapters[0].Enabled = on
		if err = db.markAdapters(t.Context(), all); err != nil {
			t.Fatal(err)
		}
		if s, want := stateOf(t, db, "ext.acme.app"), map[bool]string{false: extDisabled, true: extReady}[on]; s.Status != want {
			t.Fatalf("%+v, want %s", s, want)
		}
	}
}
