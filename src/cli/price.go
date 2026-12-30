package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"math"
	"strconv"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// The price command keeps the local rates behind every estimate. It edits
// Tokenbit's own settings; the desktop then prices the ledger again.

const (
	priceCommand  = "price"
	priceUnit     = 1000 // stored thousandths of a dollar per million tokens
	priceRounding = 1e-6
)

// pricePerMillion is a price as people read it, in dollars per million tokens.
type pricePerMillion struct {
	Model    string     `json:"model"`
	Provider string     `json:"provider,omitempty"` // the only one that the price is for
	Above    int64      `json:"above_input_tokens,omitempty"`
	From     *time.Time `json:"from,omitempty"`
	Until    *time.Time `json:"until,omitempty"`
	Input    float64    `json:"input"`
	Output   float64    `json:"output"`
	Read     *float64   `json:"cache_read"`
	Write    *float64   `json:"cache_write"`
	Hour     *float64   `json:"cache_write_1h"`
}

func asPerMillion(prices []meter.Price) []pricePerMillion {
	out := make([]pricePerMillion, 0, len(prices))
	for _, v := range prices {
		one := pricePerMillion{
			Model: v.Model, Provider: v.Provider, Above: v.Above, Input: float64(v.Input) / priceUnit, Output: float64(v.Output) / priceUnit,
			Read: knownPrice(v.Read), Write: knownPrice(v.Write), Hour: knownPrice(v.Hour),
		}
		if !v.From.IsZero() {
			one.From, one.Until = &v.From, &v.Until
		}
		out = append(out, one)
	}
	return out
}

// knownPrice keeps a rate that was never given from reading as free.
func knownPrice(n int64) *float64 {
	if n == 0 {
		return nil
	}
	usd := float64(n) / priceUnit
	return &usd
}

type priceFlags struct {
	model, provider, from, until     string
	input, output, read, write, hour string
	above                            int64
}

func runPrice(args []string, out *json.Encoder, stderr io.Writer) int {
	return runSetting(priceCommand, args, out, stderr, priceResult)
}

func priceResult(action string, args []string) (map[string]any, error) {
	raw, err := parsePriceFlags(action, args)
	if err != nil {
		return nil, err
	}
	dir, p, err := settings()
	if err != nil {
		return nil, err
	}
	switch action {
	case "set":
		return setPrice(dir, raw)
	case "remove":
		return removePrice(dir, raw)
	}
	return listPrices(p, raw.model), nil
}

func parsePriceFlags(action string, args []string) (priceFlags, error) {
	var raw priceFlags
	if err := parseSettingFlags(priceCommand, args, func(fs *flag.FlagSet) error { return bindPriceFlags(fs, action, &raw) }); err != nil {
		return raw, err
	}
	if raw.model == "" && action != "list" {
		return raw, priceError("--model is required")
	}
	if meter.Label(raw.provider) != raw.provider {
		return raw, priceError("--provider is a name as in the routes of discover")
	}
	return raw, nil
}

func bindPriceFlags(fs *flag.FlagSet, action string, raw *priceFlags) error {
	fs.StringVar(&raw.model, "model", "", "")
	switch action {
	case "list":
	case "remove":
		fs.StringVar(&raw.provider, "provider", "", "")
		fs.StringVar(&raw.from, "from", "", "")
	case "set":
		fs.StringVar(&raw.provider, "provider", "", "")
		fs.StringVar(&raw.from, "from", "", "")
		fs.StringVar(&raw.until, "until", "", "")
		fs.Int64Var(&raw.above, "above-input", 0, "")
		for name, v := range map[string]*string{
			"input": &raw.input, "output": &raw.output, "cache-read": &raw.read, "cache-write": &raw.write, "cache-write-1h": &raw.hour,
		} {
			fs.StringVar(v, name, "", "")
		}
	default:
		return priceError("use list, set or remove")
	}
	return nil
}

func priceError(reason string) error { return cliArgError{command: priceCommand, reason: reason} }

func listPrices(p meter.Preferences, model string) map[string]any {
	builtIn := []meter.Price{}
	for _, v := range meter.CatalogPrices() {
		if model == "" || v.Model == model {
			builtIn = append(builtIn, v)
		}
	}
	return map[string]any{
		"schema_version": schemaVersion, "unit": "usd_per_million_tokens", "catalog": meter.PriceCatalog,
		"built_in": asPerMillion(builtIn), "local": asPerMillion(p.PricesOf(model)),
	}
}

func setPrice(dir string, raw priceFlags) (map[string]any, error) {
	v, err := raw.price()
	if err != nil {
		return nil, err
	}
	return priceChange(meter.SetPrice(dir, v))
}

func removePrice(dir string, raw priceFlags) (map[string]any, error) {
	from, err := parseTimeBound(raw.from, priceCommand, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	before, after, err := meter.RemovePrice(dir, raw.model, raw.provider, from)
	if err == nil && len(before) == len(after) {
		return nil, priceError("no local price of this model, provider and start (tokenbit price list --model MODEL shows them)")
	}
	return priceChange(before, after, err)
}

func priceChange(before, after []meter.Price, err error) (map[string]any, error) {
	if err != nil {
		return nil, errors.Join(meter.ErrSettings, err)
	}
	return map[string]any{
		"schema_version": schemaVersion, "unit": "usd_per_million_tokens",
		"before": asPerMillion(before), "after": asPerMillion(after),
	}, nil
}

func (raw priceFlags) price() (meter.Price, error) {
	v := meter.Price{Model: raw.model, Provider: raw.provider, Above: raw.above}
	if raw.above < 0 {
		return v, priceError("--above-input out of range")
	}
	for _, x := range []struct {
		raw string
		to  *int64
	}{{raw.input, &v.Input}, {raw.output, &v.Output}, {raw.read, &v.Read}, {raw.write, &v.Write}, {raw.hour, &v.Hour}} {
		n, err := parsePrice(x.raw)
		if err != nil {
			return v, err
		}
		*x.to = n
	}
	if raw.input == "" || raw.output == "" || raw.from == "" {
		return v, priceError("--input, --output and --from are required")
	}
	from, err := parseTimeBound(raw.from, priceCommand, time.Now().UTC())
	if err != nil {
		return v, err
	}
	until, err := parseTimeBound(raw.until, priceCommand, time.Now().UTC())
	if err != nil {
		return v, err
	}
	v.From = *from
	if until != nil {
		if !until.After(*from) {
			return v, priceError("--from must precede --until")
		}
		v.Until = *until
	}
	return v, nil
}

// parsePrice reads dollars per million tokens. An empty price is unknown.
func parsePrice(raw string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	usd, err := strconv.ParseFloat(raw, 64)
	units := math.Round(usd * priceUnit)
	if err != nil || !(units > 0) || math.Abs(usd*priceUnit-units) > priceRounding {
		return 0, priceError("prices are positive dollars per million tokens with at most three decimals")
	}
	return int64(units), nil
}
