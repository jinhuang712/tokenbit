package index

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// awkwardEvents have what the columns cannot say, or say in another way.
func awkwardEvents() map[string]meter.Event {
	of := func(change func(*meter.Event)) meter.Event {
		e := event("x", 10, 4)
		e.Provider, e.Version, e.Profile, e.Creator, e.Account, e.Basis, e.Line = "anthropic", "2.1", "home", "someone", "payer", "request", 7
		change(&e)
		return e
	}
	reported, first := 0.25, instant.Add(-3*time.Second)
	return map[string]meter.Event{
		"plain":                           of(func(*meter.Event) {}),
		"bare":                            event("x", 1, 0),
		"revised":                         of(func(e *meter.Event) { e.Revised = instant.Add(time.Second) }),
		"revised at once":                 of(func(e *meter.Event) { e.Revised = instant }),
		"revised in the same millisecond": of(func(e *meter.Event) { e.At, e.Revised = instant.Add(300*time.Microsecond), instant }),
		"revised within the millisecond":  of(func(e *meter.Event) { e.Revised = instant.Add(300 * time.Microsecond) }),
		"microseconds": of(func(e *meter.Event) {
			e.At, e.Revised = instant.Add(time.Microsecond), instant.Add(time.Hour+time.Microsecond)
		}),
		"another zone":    of(func(e *meter.Event) { e.At = instant.In(time.FixedZone("", 8*3600)) }),
		"no cache figure": of(func(e *meter.Event) { e.NoCache = true }),
		"no usage":        of(func(e *meter.Event) { e.NoUsage, e.Tokens = true, meter.Event{}.Tokens }),
		"copies, a price and a long reply": of(func(e *meter.Event) {
			e.MirrorSession, e.MirrorIDs, e.ReportedUSD, e.WriteHour, e.OutputFrom, e.OutputUntil, e.OutputMS = "m", []string{"b", "a"}, &reported, 2, first, instant, 3000
		}),
		"another account and folder": of(func(e *meter.Event) { e.AccountConflict, e.ExtraProfile = true, true }),
	}
}

func storedEvents(t *testing.T, db *Store) map[string]meter.Event {
	t.Helper()
	rows, err := db.db.QueryContext(t.Context(), "SELECT "+storedColumns+" FROM facts")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	found := map[string]meter.Event{}
	for rows.Next() {
		var stored storedEvent
		if err := rows.Scan(stored.places()...); err != nil {
			t.Fatal(err)
		}
		e, err := stored.event()
		if err != nil {
			t.Fatal(err)
		}
		found[e.ID] = e
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return found
}

// throughJSON is what an older version, which kept all of it, read again.
func throughJSON(t *testing.T, e meter.Event) (meter.Event, []byte) {
	t.Helper()
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var again meter.Event
	if err := json.Unmarshal(raw, &again); err != nil {
		t.Fatal(err)
	}
	return again, raw
}

func TestRequestsComeBackWhole(t *testing.T) {
	for name, e := range awkwardEvents() {
		t.Run(name, func(t *testing.T) {
			db := database(t)
			save(t, db, change{key: "a", events: []meter.Event{e}})
			want, whole := throughJSON(t, e)
			if got := storedEvents(t, db)[e.ID]; !reflect.DeepEqual(got, want) {
				t.Errorf("%+v came back as %+v", want, got)
			}
			if _, err := db.db.ExecContext(t.Context(), "UPDATE facts SET raw=?", whole); err != nil {
				t.Fatal(err)
			}
			if got := storedEvents(t, db)[e.ID]; !reflect.DeepEqual(got, want) {
				t.Errorf("of an older version, %+v came back as %+v", want, got)
			}
		})
	}
}

// A new field of a request has to be kept as well, in a column or in raw.
func TestEveryFieldOfARequestIsKept(t *testing.T) {
	var e meter.Event
	fill(t, reflect.ValueOf(&e).Elem())
	want, _ := throughJSON(t, e)
	raw, err := packEvent(e)
	if err != nil {
		t.Fatal(err)
	}
	stored := storedEvent{stamp: e.At.UnixMilli(), revised: e.Revised.UnixMilli(), raw: raw}
	of := &stored.e
	of.ID, of.Session, of.Client, of.Provider, of.Connection, of.Account = e.ID, e.Session, e.Client, e.Provider, e.Connection, e.Account
	of.Project, of.Model, of.Version, of.MirrorSession, of.Profile, of.Creator, of.Tokens = e.Project, e.Model, e.Version, e.MirrorSession, e.Profile, e.Creator, e.Tokens
	if got, err := stored.event(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v came back as %+v, %v", want, got, err)
	}
}

// fill gives every field a value of its own.
func fill(t *testing.T, v reflect.Value) {
	t.Helper()
	number := 0
	for field, at := range v.Fields() {
		number++
		switch value := at.Addr().Interface().(type) {
		case *time.Time:
			*value = instant.Add(time.Duration(number) * time.Second)
		case *string:
			*value = field.Name
		case *[]string:
			*value = []string{field.Name}
		case *int64:
			*value = int64(number)
		case *bool:
			*value = true
		case **int64:
			*value = new(int64)
		case **float64:
			*value = new(float64)
		case *codex.Tokens:
			fill(t, at)
		default:
			t.Fatalf("no value for the field %s", field.Name)
		}
	}
}

func TestRawHasOnlyWhatTheColumnsLack(t *testing.T) {
	for name, want := range map[string][]string{
		"plain": {"basis", "line"}, "revised": {"basis", "line"}, "revised at once": {"basis", "line", "revised_at"},
		"microseconds": {"at", "basis", "line", "revised_at"}, "no usage": {"activity_only", "basis", "line"},
	} {
		raw, err := packEvent(awkwardEvents()[name])
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		if got := slices.Sorted(maps.Keys(fields)); !slices.Equal(got, want) {
			t.Errorf("%s has %q, not %q", name, got, want)
		}
	}
}
