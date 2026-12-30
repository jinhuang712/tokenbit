package index

import (
	"testing"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

// The version before may have looked. Nobody would ever correct what it left.
func TestAnAdapterThatLooksNoLongerLeavesNoTraceOfThat(t *testing.T) {
	db, reg := prepared(t)
	broken, count := true, map[string]int{}
	reader := pair(reg, &broken, count)
	if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); err == nil {
		t.Fatal("nothing failed")
	}
	hints := adapter.DiscoveryResult{Profiles: reader.found, Hints: []adapter.SubscriptionHint{{Subscription: "ext.acme.pro", Client: "ext.acme.app"}}}
	if err := db.saveDiscovery(t.Context(), reg, hints); err != nil {
		t.Fatal(err)
	}
	reg.Manifest.Capabilities = []string{adapter.CapUsage}
	if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); err != nil {
		t.Fatal(err)
	}
	states, err := db.AdapterStates(t.Context())
	if err != nil || len(states) != 1 || len(states[0].Sources) != 2 || !states[0].LastScan.IsZero() {
		t.Fatalf("%+v %v", states, err)
	}
	for _, s := range states[0].Sources {
		if s.Status != extReady || s.LastError != "" {
			t.Errorf("%+v", s)
		}
	}
}
