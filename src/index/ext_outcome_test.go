package index

import (
	"fmt"
	"maps"
	"testing"
	"time"
)

func TestAnOutcomeAddsUpWhatIsMissing(t *testing.T) {
	var d extDiagnostics
	d.note(extOutcome{name: "Work", events: 3, gaps: map[string]int{"odd": 2, "torn": 1}, used: uses{}})
	d.note(extOutcome{beside: true, events: 1, gaps: map[string]int{"odd": 4}, used: uses{}})
	d.note(extOutcome{beside: true, dropped: 5, used: uses{}})
	if d.Name != "Work" || d.Events != 1 || d.Dropped != 5 || !maps.Equal(d.allGaps(), map[string]int{"odd": 6, "torn": 1}) || d.Gaps["odd"] != 2 {
		t.Fatalf("%+v", d)
	}
	// A failure says nothing about what was there before it.
	d.note(extOutcome{code: "adapter_failed", used: uses{}})
	if d.Events != 1 || d.Gaps["odd"] != 2 {
		t.Fatalf("%+v", d)
	}
	if none := decodeDiagnostics("{"); none.Name != "" || none.allGaps() != nil {
		t.Fatalf("%+v", none)
	}
}

func TestOnlyTheConnectionsOfLateAreKept(t *testing.T) {
	now := uses{}
	for i := range maxExtUsed + 5 {
		now.note("ext.acme.app", fmt.Sprint("c", i), instant.Add(time.Duration(i)*time.Minute))
	}
	list := mergeUsed([]Use{{Client: "ext.acme.app", Connection: "c1", Last: instant.Add(24 * time.Hour)}}, now)
	if len(list) != maxExtUsed || list[0].Connection != "c1" || list[1].Connection != fmt.Sprint("c", maxExtUsed+4) {
		t.Fatal(len(list), list[:2])
	}
}
