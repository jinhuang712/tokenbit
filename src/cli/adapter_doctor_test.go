package cli

import (
	"bytes"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/index"
)

func TestADamagedEntryCanBeSeenAndRemoved(t *testing.T) {
	data := t.TempDir()
	t.Setenv("TOKENBIT_DATA_DIR", data)
	anAdapter(t, data, "bent")
	anAdapter(t, data, "fine")
	name := filepath.Join(data, adapter.RegistryFile)
	setFile(t, name, bytes.Replace(fileOf(t, name), []byte(`"id": "bent"`), []byte(`"id": "bent", "trusted": true`), 1), 0o600)
	list := tell(t, exitOK, "adapter", "list")
	if damaged := list.list(t, "damaged"); len(list.list(t, "adapters")) != 1 || list.at("adapters.id") != "fine" || len(damaged) != 1 || damaged[0] != "bent" {
		t.Fatal(list)
	}
	tell(t, exitOK, "adapter", "doctor", "bent").want(t, map[string]any{"adapters.digest": "invalid_adapter_registry", "adapters.enabled": false})
	tell(t, exitError, "adapter", "enable", "bent").want(t, map[string]any{"error": "invalid_adapter_registry"})
	tell(t, exitOK, "adapter", "disable", "fine")
	tell(t, exitOK, "adapter", "remove", "bent").want(t, map[string]any{"removed": "bent"})
	if damaged := tell(t, exitOK, "adapter", "list").list(t, "damaged"); len(damaged) != 0 {
		t.Fatal(damaged)
	}
}

func TestDoctorListsWhatIsGoneInOrder(t *testing.T) {
	for range 20 { // a map has another order each time
		states := map[string]*index.AdapterState{}
		for _, id := range []string{"d", "a", "c", "b", "e"} {
			states[id] = &index.AdapterState{Adapter: id}
		}
		var got []string
		for _, row := range doctorRows(adapter.Registry{Broken: []string{"c"}}, states) {
			got = append(got, row.ID)
		}
		if !slices.Equal(got, []string{"c", "a", "b", "d", "e"}) {
			t.Fatal(got)
		}
	}
}
