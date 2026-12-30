package meter

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Price is a local rate for one model over an explicit interval. It takes
// precedence over the built-in catalog.
type Price struct {
	Model string `json:"model"`
	// Provider limits the price to requests that this provider answered. Such a
	// price goes before one that names none.
	Provider string    `json:"provider,omitempty"`
	From     time.Time `json:"from"`
	Until    time.Time `json:"until"`
	// Above limits the price to requests whose whole input, cache included, is
	// longer than this. The highest limit that a request passes sets its rate.
	Above int64 `json:"above_input,omitempty"`
	// Integer nano-USD per token = thousandths of a dollar per million.
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
	Read   int64 `json:"read"`
	Write  int64 `json:"write"`
	Hour   int64 `json:"hour"`
}

const (
	maxPrice = 1e7 // ten thousand dollars per million tokens

	// maxEstimate is what a million tokens cost at that price, in nano-USD: ten
	// thousand dollars for one request. The index adds estimates up in 64 bits,
	// and what is far above every real one would not fit.
	maxEstimate = 1e13
)

func (v Price) valid() bool {
	return Label(v.Model) != "" && Label(v.Provider) == v.Provider && !v.From.IsZero() && v.Until.After(v.From) && Storable(v.From, v.Until) && v.Input > 0 && v.Output > 0 &&
		min(v.Above, v.Read, v.Write, v.Hour) >= 0 && max(v.Input, v.Output, v.Read, v.Write, v.Hour) <= maxPrice
}

func (v Price) covers(e Event) bool {
	return v.Model == e.Model && (v.Provider == "" || v.Provider == e.Provider) && !e.At.Before(v.From) && e.At.Before(v.Until) && (v.Above == 0 || e.Input > v.Above)
}

// Frozen standard API equivalence, not an invoice. A dated local rate takes
// precedence. Unrecognized names are never matched by substring.
const PriceCatalog = CatalogPrefix + "2026-12-23"

// CatalogPrefix begins the label of every rate of the catalog. Its date
// follows, and what kind of rate it is.
const CatalogPrefix = "standard-"

type rates struct{ input, output, read, write, hour int64 }

var catalog = map[string]rates{
	"gpt-6.3-astra":             {8000, 40000, 400, 10000, 20000},
	"gpt-6.2-astra":             {8000, 40000, 400, 10000, 20000},
	"gpt-6.2-sol":               {2000, 10000, 100, 2500, 5000},
	"gpt-6.1-sol":               {2000, 10000, 100, 2500, 5000},
	"gpt-6.1-terra":             {1000, 5000, 50, 1250, 2500},
	"gpt-6-astra":               {10000, 50000, 1000, 12500, 25000},
	"gpt-6-sol":                 {2000, 10000, 200, 2500, 5000},
	"gpt-6-luna":                {100, 500, 10, 125, 250},
	"gpt-5.6-terra":             {2000, 12000, 200, 2500, 5000},
	"gpt-5.6-luna":              {200, 1200, 20, 250, 500},
	"gpt-5.5":                   {5000, 30000, 500, 0, 0},
	"gpt-5.4":                   {2500, 15000, 250, 0, 0},
	"claude-fable-5-2":          {8000, 40000, 200, 10000, 16000},
	"claude-opus-5-6":           {4000, 20000, 200, 5000, 8000},
	"claude-sonnet-5-6":         {2000, 10000, 100, 2500, 4000},
	"claude-haiku-5-5":          {100, 500, 10, 125, 200},
	"claude-opus-5-5":           {4000, 20000, 200, 5000, 8000},
	"claude-sonnet-5-5":         {2000, 10000, 100, 2500, 4000},
	"claude-opus-5":             {5000, 25000, 500, 6250, 10000},
	"claude-opus-4-8":           {5000, 25000, 500, 6250, 10000},
	"claude-opus-4-7":           {5000, 25000, 500, 6250, 10000},
	"claude-opus-4-6":           {5000, 25000, 500, 6250, 10000},
	"claude-sonnet-4-6":         {3000, 15000, 300, 3750, 6000},
	"claude-haiku-4-5-20251001": {1000, 5000, 100, 1250, 2000},
	"gemini-4-carbon":           {4000, 20000, 200, 0, 0},
	"gemini-4-neon":             {3000, 15000, 150, 0, 0},
	"gemini-4-hydrogen":         {1500, 7500, 75, 0, 0},
	"gemini-4-helium":           {1500, 7500, 75, 0, 0},
	"gemini-3.5-flash-lite":     {300, 2500, 30, 0, 0},
	"deepseek-v4.1-flash":       {150, 600, 3, 0, 0},
	"glm-5.3":                   {1400, 4400, 260, 0, 0},
}

// longRates are the catalog's rates of a request whose whole input is long.
func longRates(model string, input int64) (rates, bool) {
	r := catalog[model]
	switch {
	case strings.HasPrefix(model, "gpt-") && input > 272000:
		return rates{2 * r.input, r.output * 3 / 2, 2 * r.read, 2 * r.write, 2 * r.hour}, true
	case model == "claude-haiku-5-5" && input > 100000:
		return rates{5 * r.input, 5 * r.output, 5 * r.read, 5 * r.write, 5 * r.hour}, true
	}
	return r, false
}

// CatalogPrices lists the built-in rates by model. They have no interval.
func CatalogPrices() []Price {
	out := make([]Price, 0, len(catalog))
	for model, r := range catalog {
		out = append(out, Price{Model: model, Input: r.input, Output: r.output, Read: r.read, Write: r.write, Hour: r.hour})
	}
	slices.SortFunc(out, func(a, b Price) int { return cmp.Compare(a.Model, b.Model) })
	return out
}

// Estimate prices one request and names the rate. Without a price it gives
// the reason instead.
func (p Preferences) Estimate(e Event) (*int64, string) {
	if e.NoUsage {
		return nil, "no_usage"
	}
	if e.NoCache {
		return nil, "cache_unknown"
	}
	local, found, conflict := p.localPrice(e)
	switch {
	case conflict:
		return nil, "price_conflict"
	case found:
		return rates{local.Input, local.Output, local.Read, local.Write, local.Hour}.charge(e, "custom:"+local.From.UTC().Format(time.RFC3339))
	}
	r, known := catalog[e.Model]
	if !known {
		return nil, "unpriced_model"
	}
	if long, ok := longRates(e.Model, e.Input); ok {
		return long.charge(e, PriceCatalog+"-long")
	}
	return r.charge(e, PriceCatalog)
}

// Relabel gives the label of a rate the date of the catalog of now. The index
// keeps the label of an earlier catalog that came to the same estimate.
func Relabel(ref string) string {
	if !strings.HasPrefix(ref, CatalogPrefix) || len(ref) < len(PriceCatalog) {
		return ref
	}
	return PriceCatalog + ref[len(PriceCatalog):]
}

// localPrice is the local price of the request's own provider, else one for all
// of them, and among these the one for the longest input that the request
// passes. Two prices for the same range contradict each other.
func (p Preferences) localPrice(e Event) (best Price, found, conflict bool) {
	for _, v := range p.Prices {
		if !v.covers(e) {
			continue
		}
		switch order := v.closer(best); {
		case found && order < 0:
		case found && order == 0:
			conflict = true
		default:
			best, found, conflict = v, true, false
		}
	}
	return best, found, conflict
}

// closer compares how closely two prices describe a request that both cover.
func (v Price) closer(o Price) int {
	switch {
	case v.Provider != "" && o.Provider == "":
		return 1
	case v.Provider == "" && o.Provider != "":
		return -1
	}
	return cmp.Compare(v.Above, o.Above)
}

func (r rates) charge(e Event, ref string) (*int64, string) {
	var n int64
	for _, x := range [5][2]int64{{e.Input - e.Cached - e.Written, r.input}, {e.Output, r.output}, {e.Cached, r.read}, {e.Written - e.WriteHour, r.write}, {e.WriteHour, r.hour}} {
		if x[0] == 0 {
			continue
		}
		if x[0] < 0 || x[1] <= 0 {
			return nil, "incomplete_rate"
		}
		if x[0] > (maxEstimate-n)/x[1] {
			return nil, "estimate_out_of_range"
		}
		n += x[0] * x[1]
	}
	return &n, ref
}

// priceEnd closes a price that has no known end.
var priceEnd = time.Date(2100, time.January, 1, 0, 0, 0, 0, time.UTC)

// SetPrice records a price and returns the model's local prices from before
// and after. Without an end it runs to the next recorded change. A price that
// it overlaps keeps the rest of its interval.
func SetPrice(dir string, v Price) (before, after []Price, err error) {
	return editPrices(dir, v.Model, func(p *Preferences) { p.applyPrice(v) })
}

// RemovePrice drops a model's local prices, or only those that start at from,
// so that the built-in rate counts again. It takes away the prices for this
// provider alone, or without one those that name no provider.
func RemovePrice(dir, model, provider string, from *time.Time) (before, after []Price, err error) {
	return editPrices(dir, model, func(p *Preferences) {
		p.Prices = slices.DeleteFunc(p.Prices, func(v Price) bool {
			return v.Model == model && v.Provider == provider && (from == nil || v.From.Equal(*from))
		})
	})
}

func editPrices(dir, model string, mutate func(*Preferences)) (before, after []Price, err error) {
	err = editPreferences(dir, func(p *Preferences) error {
		before = p.PricesOf(model)
		mutate(p)
		after = p.PricesOf(model)
		return nil
	})
	return before, after, err
}

// PricesOf lists the local prices of a model, or all of them, by interval.
func (p Preferences) PricesOf(model string) []Price {
	out := []Price{}
	for _, v := range p.Prices {
		if model == "" || v.Model == model {
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b Price) int {
		return cmp.Or(cmp.Compare(a.Model, b.Model), cmp.Compare(a.Provider, b.Provider), a.From.Compare(b.From), cmp.Compare(a.Above, b.Above))
	})
	return out
}

func (p *Preferences) applyPrice(v Price) {
	if v.Until.IsZero() {
		v.Until = p.nextPriceChange(v)
	}
	keep := make([]Price, 0, len(p.Prices)+2)
	for _, a := range p.Prices {
		if !a.sameRange(v) || !a.From.Before(v.Until) || !v.From.Before(a.Until) {
			keep = append(keep, a)
			continue
		}
		if a.From.Before(v.From) {
			left := a
			left.Until = v.From
			keep = append(keep, left)
		}
		if a.Until.After(v.Until) {
			right := a
			right.From = v.Until
			keep = append(keep, right)
		}
	}
	keep = append(keep, v)
	p.Prices = keep
}

func (v Price) sameRange(o Price) bool {
	return v.Model == o.Model && v.Provider == o.Provider && v.Above == o.Above
}

func (p *Preferences) nextPriceChange(v Price) time.Time {
	until := priceEnd
	for _, a := range p.Prices {
		if a.sameRange(v) && a.From.After(v.From) && a.From.Before(until) {
			until = a.From
		}
	}
	return until
}
