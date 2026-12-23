package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// The chart covers its own thirty days, whatever range the figures are for.
func TestModelDaysCoverTheirOwnRange(t *testing.T) {
	db := database(t)
	now := instant.Add(time.Hour)
	var events []meter.Event
	for i, days := range []int{0, 20, 40} {
		e := event(string(rune('a'+i)), 10, 1)
		e.At = instant.AddDate(0, 0, -days)
		events = append(events, e)
	}
	save(t, db, change{key: "file", events: events})
	from := now.Add(-2 * time.Hour)
	r, err := db.Query(t.Context(), Request{Command: "models", Desktop: true, Now: now, Group: "model", From: &from, Until: &now})
	if err != nil {
		t.Fatal(err)
	}
	if r.Totals.Total != 10 || len(r.ModelDays) != 2 || r.ModelDays[0].Model != "claude-opus-5-5" || r.ModelDays[0].Total != 10 {
		t.Fatal(r.Totals.Total, r.ModelDays)
	}
}
