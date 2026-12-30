package meter

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

var priceDay = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func priced(t *testing.T, dir string, at time.Time, input int64) string {
	t.Helper()
	p, err := ReadPreferences(dir)
	if err != nil {
		t.Fatal(err)
	}
	n, ref := p.Estimate(Event{Model: "m", At: at, Input: input, Output: 1, Total: input + 1})
	if n == nil {
		return ref
	}
	return time.Duration(*n).String()
}

func setPrice(t *testing.T, dir string, v Price) {
	t.Helper()
	v.Model = "m"
	if _, _, err := SetPrice(dir, v); err != nil {
		t.Fatal(err)
	}
}

// The rate for long requests replaces the short one for the whole request.
func TestPriceByInputLength(t *testing.T) {
	dir := t.TempDir()
	if got := priced(t, dir, priceDay, 1); got != "unpriced_model" {
		t.Fatal(got)
	}
	setPrice(t, dir, Price{From: priceDay, Input: 1, Output: 10})
	setPrice(t, dir, Price{From: priceDay, Input: 5, Output: 50, Above: 100})
	for input, want := range map[int64]string{100: "110ns", 101: "555ns"} {
		if got := priced(t, dir, priceDay, input); got != want {
			t.Errorf("input %d: %s, want %s", input, got, want)
		}
	}
	if got := priced(t, dir, priceDay.Add(-time.Second), 1); got != "unpriced_model" {
		t.Fatal("priced before the start", got)
	}
}

func TestPriceEditKeepsTheRestOfAnInterval(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadPreferences(dir); err != nil {
		t.Fatal(err)
	}
	day := func(n int) time.Time { return priceDay.AddDate(0, 0, n) }
	setPrice(t, dir, Price{From: day(0), Input: 1, Output: 1})
	setPrice(t, dir, Price{From: day(10), Input: 3, Output: 1})
	setPrice(t, dir, Price{From: day(4), Until: day(6), Input: 2, Output: 1})
	for n, want := range map[int]string{0: "11ns", 4: "21ns", 6: "11ns", 9: "11ns", 10: "31ns", 9000: "31ns"} {
		if got := priced(t, dir, day(n), 10); got != want {
			t.Errorf("day %d: %s, want %s", n, got, want)
		}
	}
	from := day(4)
	before, after, err := RemovePrice(dir, "m", "", &from)
	if err != nil || len(before) != 4 || len(after) != 3 {
		t.Fatal(before, after, err)
	}
	if _, after, err = RemovePrice(dir, "m", "", nil); err != nil || len(after) != 0 {
		t.Fatal(after, err)
	}
	if got := priced(t, dir, day(0), 10); got != "unpriced_model" {
		t.Fatal(got)
	}
}

func TestInvalidPriceChangesNothing(t *testing.T) {
	dir := t.TempDir()
	setup := Price{From: priceDay, Input: 1, Output: 1}
	if _, err := ReadPreferences(dir); err != nil {
		t.Fatal(err)
	}
	setPrice(t, dir, setup)
	for _, v := range []Price{
		{Model: "m", From: priceDay, Output: 1},
		{Model: "m", From: priceDay, Until: priceDay, Input: 1, Output: 1},
		{Model: "m", From: priceDay, Input: 2 * maxPrice, Output: 1},
		{Model: "m", From: priceDay, Input: 1, Output: 1, Above: -1},
	} {
		if _, _, err := SetPrice(dir, v); err == nil {
			t.Errorf("accepted %+v", v)
		}
	}
	if got := priced(t, dir, priceDay, 1); got != "2ns" {
		t.Fatal(got)
	}
}

// The catalog charges the whole of a long request at the long rate.
func TestCatalogPricesLongRequests(t *testing.T) {
	for _, c := range []struct {
		model string
		input int64
		want  string
	}{
		{"claude-haiku-5-5", 100000, "10.0005ms"},
		{"claude-haiku-5-5", 100001, "50.003ms"},
		{"gpt-6.1-sol", 272000, "544.01ms"},
		{"gpt-6.1-sol", 272001, "1.088019s"},
		{"claude-opus-5-6", 300000, "1.20002s"},
	} {
		n, ref := Preferences{}.Estimate(Event{Model: c.model, At: priceDay, Input: c.input, Output: 1, Total: c.input + 1})
		if n == nil {
			t.Errorf("%s has no price: %s", c.model, ref)
			continue
		}
		if got := time.Duration(*n).String(); got != c.want {
			t.Errorf("%s with %d tokens costs %s, want %s", c.model, c.input, got, c.want)
		}
	}
}

func TestRelabel(t *testing.T) {
	for ref, want := range map[string]string{
		CatalogPrefix + "2026-01-01":      PriceCatalog,
		CatalogPrefix + "2026-01-01-long": PriceCatalog + "-long",
		PriceCatalog:                      PriceCatalog,
		"custom:2026-01-01T00:00:00Z":     "custom:2026-01-01T00:00:00Z",
		"unpriced_model":                  "unpriced_model",
	} {
		if got := Relabel(ref); got != want {
			t.Errorf("%s became %s", ref, got)
		}
	}
}

// A price of the provider that answered goes before one for all of them.
func TestPriceOfAProvider(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadPreferences(dir); err != nil {
		t.Fatal(err)
	}
	setPrice(t, dir, Price{From: priceDay, Input: 1, Output: 1})
	setPrice(t, dir, Price{From: priceDay, Input: 9, Output: 1, Above: 100})
	setPrice(t, dir, Price{From: priceDay, Until: priceDay.AddDate(0, 0, 5), Input: 3, Output: 1, Provider: "acme"})
	setPrice(t, dir, Price{From: priceDay, Until: priceDay.AddDate(0, 0, 5), Input: 4, Output: 1, Provider: "acme", Above: 1000})
	p, err := ReadPreferences(dir)
	if err != nil || len(p.Prices) != 4 {
		t.Fatal("one price took the place of another", p.Prices, err)
	}
	for _, c := range []struct {
		provider string
		day      int
		input    int64
		want     int64
	}{
		{"", 0, 10, 11}, {"other", 0, 10, 11}, {"other", 0, 200, 1801},
		{"acme", 0, 10, 31}, {"acme", 0, 200, 601}, {"acme", 0, 2000, 8001},
		{"acme", 6, 10, 11}, {"acme", 6, 200, 1801}, // its own price has ended
	} {
		n, ref := p.Estimate(Event{Model: "m", Provider: c.provider, At: priceDay.AddDate(0, 0, c.day), Input: c.input, Output: 1, Total: c.input + 1})
		if n == nil || *n != c.want {
			t.Errorf("%+v: %v %s", c, n, ref)
		}
	}
	p.Prices = append(p.Prices, Price{Model: "m", Provider: "acme", From: priceDay, Until: priceEnd, Input: 7, Output: 7})
	if n, ref := p.Estimate(Event{Model: "m", Provider: "acme", At: priceDay, Input: 1, Output: 1, Total: 2}); n != nil || ref != "price_conflict" {
		t.Error("two prices of one provider do not contradict", n, ref)
	}
	if n, _ := p.Estimate(Event{Model: "m", Provider: "other", At: priceDay, Input: 1, Output: 1, Total: 2}); n == nil || *n != 2 {
		t.Error("they spoil the price for the others", n)
	}
	if _, _, err := SetPrice(dir, Price{Model: "m", Provider: "not a name", From: priceDay, Input: 1, Output: 1}); err == nil {
		t.Error("took a provider that is no name")
	}
	// What names no provider is written as before.
	if data, err := json.Marshal(Price{Model: "m"}); err != nil || strings.Contains(string(data), "provider") {
		t.Error(string(data), err)
	}
}

// Prices of different providers live beside each other, also when they start on
// the same day.
func TestRemovingThePriceOfAProvider(t *testing.T) {
	from, later := priceDay, priceDay.AddDate(0, 0, 9)
	for _, c := range []struct {
		provider string
		from     *time.Time
		stay     []string
	}{
		{"acme", &from, []string{"", "acme later", "other"}},
		{"acme", nil, []string{"", "other"}},
		{"", &from, []string{"acme", "acme later", "other"}},
		{"", nil, []string{"acme", "acme later", "other"}},
		{"acme", &later, []string{"", "acme", "other"}},
		{"nobody", nil, []string{"", "acme", "acme later", "other"}},
	} {
		dir := t.TempDir()
		if _, err := ReadPreferences(dir); err != nil {
			t.Fatal(err)
		}
		setPrice(t, dir, Price{From: from, Input: 1, Output: 1})
		setPrice(t, dir, Price{From: from, Input: 2, Output: 1, Provider: "other"})
		setPrice(t, dir, Price{From: from, Input: 3, Output: 1, Provider: "acme"})
		setPrice(t, dir, Price{From: later, Input: 4, Output: 1, Provider: "acme"})
		before, after, err := RemovePrice(dir, "m", c.provider, c.from)
		var stay []string
		for _, v := range after {
			name := v.Provider
			if v.From.Equal(later) {
				name += " later"
			}
			stay = append(stay, name)
		}
		if err != nil || len(before) != 4 || !slices.Equal(stay, c.stay) {
			t.Errorf("without %q from %v there are %q, want %q (%v)", c.provider, c.from, stay, c.stay, err)
		}
	}
}

// However many tokens a request claims, its estimate fits into a sum.
func TestNoEstimateIsOutOfRange(t *testing.T) {
	dear := Preferences{Prices: []Price{{Model: "m", From: priceDay, Until: priceEnd, Input: maxPrice, Output: maxPrice, Read: maxPrice}}}
	for input, want := range map[int64]string{1e6: "custom:2026-12-01T00:00:00Z", 1e6 + 1: "estimate_out_of_range", 1e12: "estimate_out_of_range", math.MaxInt64: "estimate_out_of_range"} {
		n, ref := dear.Estimate(Event{Model: "m", At: priceDay, Input: input, Total: input})
		if ref != want || (n != nil) != strings.HasPrefix(want, "custom:") || n != nil && *n != maxEstimate {
			t.Errorf("%d tokens: %v %s", input, n, ref)
		}
	}
	// The parts add up, too.
	if n, ref := dear.Estimate(Event{Model: "m", At: priceDay, Input: 1e6, Cached: 5e5, Output: 1, Total: 1e6 + 1}); n != nil || ref != "estimate_out_of_range" {
		t.Error(n, ref)
	}
}
