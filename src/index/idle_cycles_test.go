package index

import (
	"github.com/jinhuang712/tokenbit/src/meter"
	"testing"
)

func TestIdleHistoryDoesNotStartAnotherCycle(t *testing.T) {
	old := weekUntil("one", 170, 70, 2)
	idle := weekReading("one", 1, 0)
	other := weekReading("two", 1, 0)
	db := accountStore(t, meter.Preferences{}, []meter.Sample{old, idle, other}, nil)
	for _, cmd := range []string{"", "models", "windows"} {
		r := overview(t, db, Request{Command: cmd})
		c := r.IdleCycles[old.Group()]
		if len(r.IdleCycles) != 1 || c == nil || !c.Reset.Equal(old.Reset) || c.Back != 1 || c.Account != "one" {
			t.Fatal(cmd, r.IdleCycles)
		}
		if r.Cycle != nil {
			t.Fatal("history applied without a selection")
		}
	}
}
