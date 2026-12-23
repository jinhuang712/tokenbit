package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// goReport is OpenCode Go on the plan given: 3 dollars of one model and one
// of another here, and a fifth of the month gone by the official reading.
func goReport(t *testing.T, plan string, gauge bool) *ExpectedValue {
	t.Helper()
	p := meter.Preferences{Plans: map[string]string{"opencode-go": plan}}
	if plan == "" {
		p.Plans = nil
	}
	return goQuery(t, p, gauge, Request{Command: "overview", Subscription: "opencode-go"}).Expected
}

func goQuery(t *testing.T, p meter.Preferences, gauge bool, q Request) Report {
	t.Helper()
	used, reset := 20.0, instant.Add(10*24*time.Hour)
	price := meter.Price{From: instant.AddDate(-1, 0, 0), Until: instant.AddDate(1, 0, 0), Input: 1e6, Output: 1e6}
	var events []meter.Event
	for id, model := range map[string]string{"a": "deepseek-v4.1-flash", "b": "kimi-k3", "c": "a-model-without-a-limit"} {
		e := event(id, 1000, 0)
		if id == "a" {
			e.Input, e.Total = 3000, 3000
		}
		e.Client, e.Connection, e.Model, e.At = "opencode", "opencode-go", model, instant.AddDate(0, 0, -40)
		events = append(events, e)
		price.Model = model
		p.Prices = append(p.Prices, price)
	}
	c := change{key: "fixture", events: events}
	if gauge {
		c.windows = []meter.Sample{{Period: "monthly", Client: "opencode", Subscription: "opencode-go", Account: "go", Pool: "go", Minutes: 31 * 24 * 60, AsOf: instant.Add(-time.Minute), Reset: reset, Fixed: true, Used: &used}}
	}
	db := database(t)
	if err := db.commit(t.Context(), []change{c}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	q.Desktop, q.Now, q.Inferred = true, instant, true
	r, err := db.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestExpectedValueFromPublishedLimits(t *testing.T) {
	// Go allows 100 dollars of the first model or 15 of the second, so three
	// dollars and one take 3/100 and 1/15 of the month.
	want := 4 / (3./100 + 1./15)
	v := goReport(t, "go", true)
	checkAmount(t, "month", v.PeriodUSD, want)
	checkAmount(t, "week", v.WeekUSD, want/2)
	checkAmount(t, "share", v.UsedShare, .2)
	if end := instant.Add(10 * 24 * time.Hour); !v.ByLimits() || !v.End.Equal(end) || !v.From.Equal(end.Local().AddDate(0, -1, 0)) {
		t.Errorf("the month of the reading is the period: %+v", v)
	}
	if len(v.Models) != 2 || v.Models[0] != "deepseek-v4.1-flash" || v.Used.Count != 0 {
		t.Errorf("%+v", v)
	}
	checkAmount(t, "go-plus", goReport(t, "go-plus", true).PeriodUSD, 4/(3./200+1./60))
	// Without a reading the share is what this machine used.
	checkAmount(t, "local share", goReport(t, "go", false).UsedShare, 0)
	if v := goReport(t, "", true); v.ByLimits() || v.PeriodUSD != nil {
		t.Errorf("guessed the plan: %+v", v)
	}
}
