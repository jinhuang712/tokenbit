package adapter

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// The file of the registry is read entry by entry. One that is damaged, or that
// somebody widened by hand, runs nothing and stays as it is until its owner
// removes or adds it again. The others do not suffer from it.

type registryDoc struct {
	Schema   int               `json:"schema_version"`
	Adapters []json.RawMessage `json:"adapters"`
}

// registryEntry is one adapter in the file. Of a broken one only the ID is
// known, and maybe not even that.
type registryEntry struct {
	reg    RegisteredAdapter
	broken bool
	raw    json.RawMessage // of a broken one, as the file has it
}

// Registry is what a data folder knows of adapters.
type Registry struct {
	Adapters []RegisteredAdapter
	Broken   []string // the IDs of damaged entries, as far as they can be read
}

// LoadRegistry reads the registry of a data folder with its damaged entries.
func LoadRegistry(dataDir string) (Registry, error) {
	var out Registry
	list, err := readEntries(dataDir)
	for _, e := range list {
		if e.broken {
			out.Broken = append(out.Broken, e.reg.ID)
		} else {
			out.Adapters = append(out.Adapters, e.reg)
		}
	}
	return out, err
}

// ReadRegistry lists the adapters of a data folder by their IDs, without the
// entries that are damaged.
func ReadRegistry(dataDir string) ([]RegisteredAdapter, error) {
	all, err := LoadRegistry(dataDir)
	return all.Adapters, err
}

// FindAdapter finds one adapter in the registry of a data folder.
func FindAdapter(dataDir, id string) (RegisteredAdapter, error) {
	list, err := readEntries(dataDir)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	one, err := findEntry(list, id)
	if err != nil {
		return RegisteredAdapter{}, err
	}
	return one.reg, nil
}

func findEntry(list []registryEntry, id string) (*registryEntry, error) {
	i := slices.IndexFunc(list, func(e registryEntry) bool { return e.reg.ID == id })
	switch {
	case i < 0 || id == "":
		return nil, ErrUnknownAdapter
	case list[i].broken:
		return nil, fmt.Errorf("%w: the entry of this adapter", ErrRegistry)
	}
	return &list[i], nil
}

func without(list []registryEntry, id string) []registryEntry {
	return slices.DeleteFunc(slices.Clone(list), func(e registryEntry) bool { return e.reg.ID == id })
}

func readEntries(dataDir string) ([]registryEntry, error) {
	data, err := readBounded(filepath.Join(dataDir, RegistryFile), maxRegistrySize)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrRegistry
	}
	var doc registryDoc
	if decodeStrict(data, &doc) != nil || doc.Schema != registrySchema || len(doc.Adapters) > maxAdapters {
		return nil, ErrRegistry
	}
	out := make([]registryEntry, 0, len(doc.Adapters))
	count := map[string]int{}
	for _, raw := range doc.Adapters {
		e := decodeEntry(raw)
		count[e.reg.ID]++
		out = append(out, e)
	}
	for i, e := range out {
		if !e.broken && count[e.reg.ID] > 1 { // nobody can say which of them was approved
			out[i] = registryEntry{reg: RegisteredAdapter{ID: e.reg.ID}, broken: true, raw: doc.Adapters[i]}
		}
	}
	return out, nil
}

func decodeEntry(raw json.RawMessage) registryEntry {
	var reg RegisteredAdapter
	if decodeStrict(raw, &reg) == nil && reg.valid() {
		return registryEntry{reg: reg}
	}
	var known struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &known) != nil || !meter.ValidExtSegment(known.ID) {
		known.ID = ""
	}
	return registryEntry{reg: RegisteredAdapter{ID: known.ID}, broken: true, raw: raw}
}

func (e registryEntry) encode() (json.RawMessage, error) {
	if e.broken {
		return e.raw, nil
	}
	return json.Marshal(e.reg)
}

func saveEntries(dataDir string, list []registryEntry) error {
	if len(list) > maxAdapters {
		return fmt.Errorf("%w: too many adapters", ErrRegistry)
	}
	slices.SortStableFunc(list, func(a, b registryEntry) int { return cmp.Compare(a.reg.ID, b.reg.ID) })
	doc := registryDoc{Schema: registrySchema, Adapters: []json.RawMessage{}}
	for _, e := range list {
		raw, err := e.encode()
		if err != nil {
			return ErrRegistry
		}
		doc.Adapters = append(doc.Adapters, raw)
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil || len(data) >= maxRegistrySize {
		return ErrRegistry
	}
	if writeWhole(dataDir, RegistryFile, append(data, '\n')) != nil {
		return ErrRegistryWrite
	}
	return nil
}
