package index

import (
	"testing"
	"time"
)

func TestATurnWaitsAfterFailuresAndForQuietFiles(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	busy := func() {}
	slot := &extSlot{cancel: busy}
	for i, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
		slot.record(now, time.Second, extResult{err: errNoProgress})
		if slot.next.Sub(now) != want {
			t.Fatal(i, slot.next.Sub(now))
		}
	}
	slot.want(now.Add(extDebounce), extChanged)
	if slot.next.Sub(now) != extMaxBackoff {
		t.Fatal("a change of a file ends the wait of a broken adapter")
	}
	slot.want(now, extAsked)
	if !slot.next.Equal(now) {
		t.Fatal("somebody asks, and waits")
	}
	slot.record(now, 4*time.Second, extResult{looked: true, watch: []string{"x"}})
	if slot.failures != 0 || slot.next.Sub(now) != extPeriod || len(slot.watch) != 1 {
		t.Fatalf("%+v", slot)
	}
	slot.want(now.Add(extDebounce), extChanged)
	if slot.next.Sub(now) != 36*time.Second {
		t.Fatal("a slow adapter follows every write", slot.next.Sub(now))
	}
	// What changes during a turn brings another one.
	slot.cancel = busy
	slot.want(now, extChanged)
	slot.record(now, 0, extResult{})
	if slot.next.Sub(now) != extDebounce {
		t.Fatal(slot.next.Sub(now))
	}
	// The rest of a long log comes after a pause, which leaves room for others.
	slot.record(now, time.Second, extResult{more: true})
	if slot.next.Sub(now) != 9*time.Second {
		t.Fatal("the rest of a long log", slot.next.Sub(now))
	}
	slot.record(now, time.Hour, extResult{more: true})
	if slot.next.Sub(now) != extPeriod {
		t.Fatal("it waits longer than for its usual turn", slot.next.Sub(now))
	}
}

func TestOneProfileThatFailsRestsAlone(t *testing.T) {
	db, reg := prepared(t)
	broken, count := true, map[string]int{}
	reader := pair(reg, &broken, count)
	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	slot := &extSlot{reg: reg, reader: reader}
	turn := func() {
		t.Helper()
		slot.record(now, time.Second, db.syncAdapter(t.Context(), reg, reader, slot.resting(now)))
	}
	turn()
	if slot.failures != 0 || slot.next.Sub(now) != extFirstBackoff || slot.holds.Sub(now) != 9*time.Second {
		t.Fatalf("one profile holds up the other: %+v", slot)
	}
	// A file changes: the good one is read, and the bad one rests on.
	now = now.Add(10 * time.Second)
	slot.want(now.Add(extDebounce), extChanged)
	if slot.next.Sub(now) != extDebounce {
		t.Fatal("a change of a file waits", slot.next.Sub(now))
	}
	turn()
	if count["good"] != 2 || count["bad"] != 1 || slot.next.Sub(now) != 20*time.Second {
		t.Fatal(count, slot.next.Sub(now))
	}
	if s := stateOf(t, db, "ext.acme.app"); s.Profile != "bad" || s.Status != extRestricted || s.LastError != "adapter_failed" {
		t.Fatalf("%+v", s)
	}
	// Each failure doubles its rest, and nobody else's.
	now = slot.next
	turn()
	if count["bad"] != 2 || slot.next.Sub(now) != 2*extFirstBackoff {
		t.Fatal(count, slot.next.Sub(now))
	}
	// Somebody asks, and it is read at once.
	broken = false
	slot.want(now, extAsked)
	turn()
	if count["bad"] != 3 || slot.next.Sub(now) != extPeriod || len(slot.rests) != 0 {
		t.Fatal(count, slot.next.Sub(now), slot.rests)
	}
	// One that is gone rests no longer.
	broken = true
	turn()
	reader.found = reader.found[1:]
	turn()
	if len(slot.rests) != 0 || slot.next.Sub(now) != extPeriod {
		t.Fatal(slot.rests, slot.next.Sub(now))
	}
}
