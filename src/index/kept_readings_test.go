package index

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// readingsTx runs a test on the first scope of the fixture.
func readingsTx(t *testing.T, db *Store, run func(tx *sql.Tx, stmt *sql.Stmt, sc scopeCount)) {
	t.Helper()
	err := db.withWriteTx(t.Context(), func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(t.Context(), "SELECT file='local',sample FROM windows WHERE scope=? AND stamp>=? AND stamp<? ORDER BY stamp,file")
		if err != nil {
			return err
		}
		defer func() { _ = stmt.Close() }()
		var sc scopeCount
		if err := tx.QueryRowContext(t.Context(), "SELECT min(scope) FROM windows").Scan(&sc.scope); err != nil {
			return err
		}
		run(tx, stmt, sc)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func sameSeries(a, b []meter.Sample) bool {
	return slices.EqualFunc(a, b, func(a, b meter.Sample) bool {
		return a.AsOf.Equal(b.AsOf) && *a.Used == *b.Used && a.Client == b.Client
	})
}

func TestReadingsAreReadOnceForAnAnswer(t *testing.T) {
	hour := func(n int) int64 { return instant.Add(time.Duration(n) * time.Hour).UnixMilli() }
	readingsTx(t, readingsFixture(t), func(tx *sql.Tx, stmt *sql.Stmt, sc scopeCount) {
		kept := &keptReadings{hour(2), hour(20), map[string]map[seriesKey][]meter.Sample{}}
		read := func(from func(context.Context, *sql.Stmt, scopeCount, int64, int64) (map[seriesKey][]meter.Sample, error), span [2]int64) map[seriesKey][]meter.Sample {
			got, err := from(t.Context(), stmt, sc, span[0], span[1])
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		ranges := [][2]int64{{hour(2), hour(20)}, {hour(5), hour(9)}, {hour(5) + 1, hour(9) + 1}, {hour(19), hour(20)}, {hour(2) + 1, hour(3)}}
		var want []map[seriesKey][]meter.Sample
		for _, span := range ranges {
			want = append(want, read(scanPoolReadingGroups, span))
		}
		if len(want[0]) != 2 || len(want[4]) != 0 {
			t.Errorf("the ranges have %d and %d series", len(want[0]), len(want[4]))
		}
		read(kept.read, ranges[1])
		if _, err := tx.ExecContext(t.Context(), "DELETE FROM windows"); err != nil {
			t.Fatal(err)
		}
		for i, span := range ranges {
			if got := read(kept.read, span); !maps.EqualFunc(got, want[i], sameSeries) {
				t.Errorf("range %d has %d series, not %d", i, len(got), len(want[i]))
			}
		}
		// The rest is not kept, so it comes from the database, which is empty now.
		if len(read(kept.read, [2]int64{hour(1), hour(5)}))+len(read(kept.read, [2]int64{hour(5), hour(21)})) != 0 {
			t.Error("more is kept than was read")
		}
	})
}

func TestAnAnswerLetsGoOfTheReadings(t *testing.T) {
	r, err := readingsFixture(t).Query(t.Context(), Request{Command: "economics", Now: instant.Add(30 * time.Hour)})
	if err != nil || r.Filter.kept != nil {
		t.Error("the answer holds on to the readings", err)
	}
}
