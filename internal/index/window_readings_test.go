package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestWeekIsForecastFromTheDayBefore(t *testing.T) {
	db := database(t)
	now := time.Now().UTC()
	gauge := func(ago time.Duration, reset time.Time, used float64) meter.Sample {
		return meter.Sample{Client: "codex", Pool: "p", Account: "a", Subscription: "chatgpt", AsOf: now.Add(-ago), Minutes: 10080, Reset: reset, Used: &used, Fixed: true}
	}
	reset := now.Add(84 * time.Hour)
	save(t, db, change{key: "w", windows: []meter.Sample{gauge(100*time.Hour, now.Add(-90*time.Hour), 99), gauge(48*time.Hour, reset, 10), gauge(25*time.Hour, reset, 55), gauge(time.Minute, reset, 60), gauge(0, reset, 60)}})
	r, err := db.Query(t.Context(), Request{Command: "windows", Now: now.Add(time.Second)})
	// 60 points in 84 hours would end early, 5 points in the last 25 do not.
	if err != nil || len(r.Windows) != 1 || r.Windows[0].Risk || r.Windows[0].Rate != .2 {
		t.Fatal(err, r.Windows)
	}
}
